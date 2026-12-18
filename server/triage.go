package server

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/norma/harness"
	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/db"
)

// startTriageTask launches the single restricted triage run for a triage-mode
// task. The planner/worker engine loops are never started for these tasks.
func (s *Server) startTriageTask(t *Task) {
	if t == nil || t.TaskMode != db.TaskModeTriage {
		return
	}
	s.triageMu.Lock()
	if s.triageRunning == nil {
		s.triageRunning = map[string]bool{}
	}
	if s.triageRunning[t.ID] {
		s.triageMu.Unlock()
		return
	}
	s.triageRunning[t.ID] = true
	s.triageMu.Unlock()

	clear := func() {
		s.engine.started.Delete(t.ID)
		s.triageMu.Lock()
		delete(s.triageRunning, t.ID)
		s.triageMu.Unlock()
	}

	// Register inside deleteMu's read lock so StopTask cannot race WG.Add with
	// Wait; the triage run is then cancelled and awaited by task deletion.
	s.engine.deleteMu.RLock()
	if s.engine.IsDeleting(t.ID) {
		s.engine.deleteMu.RUnlock()
		clear()
		return
	}
	rt := s.engine.registerTaskRoutines(s.ctx, t.ID, 1)
	s.engine.deleteMu.RUnlock()
	if rt == nil {
		clear()
		return
	}
	s.engine.started.Store(t.ID, true)
	s.engine.touch(t.ID)
	s.engine.startDeadlineCoordinator(s.ctx, t)
	runTaskRoutine(rt, func(loopCtx context.Context) {
		defer clear()
		s.runTriageTask(loopCtx, t)
	})
}

func (s *Server) runTriageTask(parent context.Context, t *Task) {
	if t == nil || t.TaskMode != db.TaskModeTriage || t.Store == nil || s.engine.IsDeleting(t.ID) {
		return
	}
	ctx := s.engine.execContextFor(parent, t.ID)
	if ctx.Err() != nil || s.engine.IsPaused(t.ID) {
		return
	}
	if !s.engine.beginTaskOperation(t.ID) {
		return
	}
	defer s.engine.decInflight(t.ID)
	s.engine.stampFirstRun(t)
	ctx = s.engine.clockCtx(ctx, t, false)
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || taskID <= 0 {
		return
	}
	var hooks harness.HookRunner
	if t.TargetGuard != nil {
		hooks = t.TargetGuard.Hooks()
	}
	s.engine.emitActivity(t, db.Activity{
		Worker: "triage", Kind: "text",
		Summary: "Reviewing recorded findings and maintaining finding cases",
	})
	s.engine.BeginLLMCall(t.ID)
	bundle := s.agentsForTask(t)
	text, runErr := bundle.main.RunTriage(ctx, taskID, s.m.Assets(), t.Store, t.Goal, t.Description, hooks, func(a db.Activity) {
		s.engine.emitActivity(t, a)
	})
	s.engine.EndLLMCall(t.ID)
	if s.engine.IsDeleting(t.ID) || s.engine.IsPaused(t.ID) || s.engine.isSettling(t.ID) || ctx.Err() != nil {
		return
	}
	if runErr != nil {
		// The deadline coordinator owns the terminal state once the task's
		// absolute deadline has passed; do not race it with "failed".
		if dl := t.lifecycleSnapshot().DeadlineAt; dl > 0 && time.Now().Unix() >= dl {
			s.engine.emitActivity(t, db.Activity{
				Worker: "triage", Kind: "result", IsError: true,
				Summary: "Finding triage stopped at the task deadline", Detail: runErr.Error(),
			})
			return
		}
		msg := "Finding triage failed: " + runErr.Error()
		log.Printf("[triage] task %s: %s", t.ID, msg)
		s.engine.emitActivity(t, db.Activity{
			Worker: "triage", Kind: "result", IsError: true, Summary: msg, Detail: runErr.Error(),
		})
		if won, ferr := s.m.SetTaskStatusGuarded(t.ID, "failed", ""); ferr != nil {
			log.Printf("[triage] task %s failed to persist failed status: %v", t.ID, ferr)
		} else if won {
			go s.reconcileConcurrency()
		}
		return
	}
	summary := strings.TrimSpace(text)
	if summary == "" {
		summary = "Finding triage completed"
	}
	s.engine.emitActivity(t, db.Activity{
		Worker: "triage", Kind: "result", Summary: truncateActivityText(summary, 500), Detail: summary,
	})
	if won, ferr := s.m.SetTaskStatusGuarded(t.ID, "done", ""); ferr != nil {
		log.Printf("[triage] task %s failed to persist done status: %v", t.ID, ferr)
	} else if won {
		go s.reconcileConcurrency()
	}
}

func truncateActivityText(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

// triageClient builds the advisory triage client from the configured profile, or
// nil when triage is off. The profile's base_url must serve the decision-model
// contract at <base_url>/systemone; the model is the profile's model. Built per
// agent run (cheap: one settings read + one profile read), so toggling the setting
// takes effect on the next run without an agent rebuild.
//
// Fail-open by design: an unreadable setting, a missing profile or a profile with
// no base_url/model returns nil, and report_finding behaves exactly as before.
func (s *Server) triageClient() agent.TriageClient {
	id := s.triageProfileID()
	if id <= 0 {
		return nil
	}
	p, err := s.m.pg.ProfileByID(id)
	if err != nil || p == nil {
		return nil
	}
	if strings.TrimSpace(p.BaseURL) == "" || strings.TrimSpace(p.Model) == "" {
		return nil
	}
	client := s.triageHTTPClient(p.BaseURL)
	if client == nil {
		return nil
	}
	slog.Info("[triage] initialized triage client", "profile_id", id)
	return &agent.SystemOneClient{BaseURL: p.BaseURL, APIKey: p.APIKey, Model: p.Model, HTTP: client}
}

// triageHTTPClient builds the HTTP client for the decision endpoint under the same
// endpoint guard the model-list path uses (SUNCROW_LLM_PRIVATE_ENDPOINTS, private and
// metadata addresses refused, redirects not followed). A triage profile is a stored
// base_url: without the guard, pointing it at an internal host makes the server dial
// that host on every report_finding. A refused base_url returns nil and triage stays
// off — the same fail-open path as every other triage failure.
func (s *Server) triageHTTPClient(baseURL string) *http.Client {
	g := newModelURLGuard(s)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := g.validateURL(ctx, baseURL, "triage"); err != nil {
		slog.Warn("[triage] base_url refused, dedup stays off", "err", err)
		return nil
	}
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.Proxy = nil // a proxy fetches the target itself and would bypass the dial guard
	tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: g.blockDial}).DialContext
	return &http.Client{
		Transport: tr,
		Timeout:   agent.TriageHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("triage: redirects are not followed")
		},
	}
}

// applyTriageThreshold pushes the stored threshold into the agent package. Called on
// boot and on a settings change; an unreadable or out-of-range value keeps the current
// threshold. 0 is in range and means "back to the default" (SetTriageMinConfidence).
func (s *Server) applyTriageThreshold() {
	if s.m.pg == nil {
		return
	}
	raw, ok, err := s.m.pg.GetSetting(settingTriageMinConfidence)
	if err != nil || !ok {
		return
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && v >= 0 && v <= 1 {
		agent.SetTriageMinConfidence(v)
	}
}

// triageMinConfidence reports the stored threshold for the settings API (0 = default).
func (s *Server) triageMinConfidence() float64 {
	if s.m.pg == nil {
		return 0
	}
	raw, ok, err := s.m.pg.GetSetting(settingTriageMinConfidence)
	if err != nil || !ok {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return v
}

// triageProfileID returns the configured triage profile id, 0 when off or unreadable.
func (s *Server) triageProfileID() int64 {
	if s.m.pg == nil {
		return 0
	}
	raw, ok, err := s.m.pg.GetSetting(settingTriageProfile)
	if err != nil || !ok {
		return 0
	}
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}
