package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

func (s *Server) taskExecutionStore() *db.TaskExecutionStore {
	if s.m.pg == nil {
		return nil
	}
	return s.m.pg.TaskExecution()
}

func writeTaskExecutionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrTaskExecutionNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrTaskExecutionInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrTaskExecutionForbidden):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, db.ErrTaskExecutionNotReady):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrEgressReservation), errors.Is(err, db.ErrEgressCapacity):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, link.ErrProxyLinkOffline):
		writeErr(w, http.StatusConflict, "bound proxy agent link is offline")
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func taskIDFromPath(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id <= 0 {
		return 0, db.ErrTaskExecutionInvalid
	}
	return id, nil
}

func (s *Server) taskExecutionGet(w http.ResponseWriter, r *http.Request) {
	store := s.taskExecutionStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	binding, err := store.GetBinding(r.Context(), taskID)
	if err != nil {
		writeTaskExecutionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, binding)
}

// taskExecutionPreflight is the only way to create a task egress reservation.
// It binds a worker and a tunnel from the same company, freezes the current
// approved scope, then installs the reservation on both live links before
// returning the one-time egress token.
func (s *Server) taskExecutionPreflight(w http.ResponseWriter, r *http.Request) {
	store := s.taskExecutionStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var req db.TaskPreflightRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeProxyBody(w, r, &req) {
			return
		}
	}
	if req.LocalWorker {
		if s.sandboxMode != "required" || s.localSandbox == nil {
			writeErr(w, http.StatusConflict, "panel-local worker is not configured")
			return
		}
		if err := s.localEgress.ready(); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		hctx, hcancel := context.WithTimeout(r.Context(), 5*time.Second)
		h, herr := s.localSandbox.Health(hctx)
		hcancel()
		if herr != nil || !h.OK || !h.Docker {
			writeErr(w, http.StatusConflict, "panel-local worker is unavailable")
			return
		}
	}
	result, err := store.Preflight(r.Context(), taskID, req, s.approver(r))
	if err != nil {
		writeTaskExecutionError(w, err)
		return
	}
	if err := s.installEgressReservation(r.Context(), result); err != nil {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = store.Release(releaseCtx, taskID, s.approver(r), "preflight control install failed")
		cancel()
		writeTaskExecutionError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) installEgressReservation(
	ctx context.Context, result *db.TaskPreflightResult,
) error {
	if result == nil || result.Binding.Reservation == nil {
		return fmt.Errorf("%w: reservation was not created", db.ErrEgressReservation)
	}
	res := result.Binding.Reservation
	taskID := strconv.FormatInt(result.Binding.TaskID, 10)
	prepareID := uuid.NewString()
	prepare := link.EgressPrepare{
		Type: link.ControlEgressPrepare, RequestID: prepareID,
		ReservationID: res.ReservationID, TaskID: taskID,
		CompanyID: res.CompanyID, ScopeRevision: res.ScopeRevision,
		ScopeDomains: res.Scope.Domains, ScopeCIDRs: res.Scope.CIDRs,
		TokenHash: link.TokenHash(result.EgressToken), ExpiresAt: res.ExpiresAt,
		MaxStreams: res.MaxStreams,
	}
	tunnelCtx, tunnelCancel := context.WithTimeout(ctx, 5*time.Second)
	_, err := s.sendAgentControlWait(tunnelCtx, result.Tunnel.ID, prepareID, prepare)
	tunnelCancel()
	if err != nil {
		// A timed-out ack can still mean the tunnel installed the reservation.
		// Best-effort release so it does not keep an orphan until expiry.
		_ = s.sendAgentControl(result.Tunnel.ID, "", link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: res.ReservationID, TaskID: taskID,
			Reason: "tunnel grant failed",
		})
		return fmt.Errorf("install reservation on tunnel: %w", err)
	}
	grantID := uuid.NewString()
	if result.Worker.ID == "" {
		if err := s.localEgress.register(
			result.Binding.TaskID, res.ReservationID, result.EgressToken, res.ExpiresAt,
		); err != nil {
			_ = s.sendAgentControl(result.Tunnel.ID, "", link.EgressRelease{
				Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
				ReservationID: res.ReservationID, TaskID: taskID,
				Reason: "panel-local front door registration failed",
			})
			return fmt.Errorf("register panel-local egress: %w", err)
		}
		return nil
	}
	grant := link.EgressReservation{
		Type: link.ControlEgressReservation, RequestID: grantID,
		ReservationID: res.ReservationID, TaskID: taskID,
		CompanyID: res.CompanyID, ScopeRevision: res.ScopeRevision,
		Token: result.EgressToken, ExpiresAt: res.ExpiresAt,
		ScopeDomains: res.Scope.Domains, ScopeCIDRs: res.Scope.CIDRs,
	}
	workerCtx, workerCancel := context.WithTimeout(ctx, 5*time.Second)
	ack, err := s.sendAgentControlWait(workerCtx, result.Worker.ID, grantID, grant)
	workerCancel()
	if err != nil {
		release := link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: res.ReservationID, TaskID: taskID,
			Reason: "worker grant failed",
		}
		// The worker may have installed the grant and opened the bridge just
		// after the panel's ack deadline. Release both sides so a late install
		// cannot leave an orphan listener behind.
		_ = s.sendAgentControl(result.Worker.ID, "", release)
		_ = s.sendAgentControl(result.Tunnel.ID, "", release)
		return fmt.Errorf("install reservation on worker: %w", err)
	}
	if ack.ProxyURL == "" {
		release := link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: res.ReservationID, TaskID: taskID,
			Reason: "worker did not return a bridge endpoint",
		}
		_ = s.sendAgentControl(result.Worker.ID, "", release)
		_ = s.sendAgentControl(result.Tunnel.ID, "", release)
		return fmt.Errorf("install reservation on worker: %w", db.ErrEgressReservation)
	}
	if err := s.taskExecutionStore().SetWorkerBridge(
		ctx, res.ReservationID, ack.ProxyURL, ack.Socks5URL,
	); err != nil {
		release := link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: res.ReservationID, TaskID: taskID,
			Reason: "worker bridge endpoint could not be persisted",
		}
		_ = s.sendAgentControl(result.Worker.ID, "", release)
		_ = s.sendAgentControl(result.Tunnel.ID, "", release)
		return fmt.Errorf("persist worker bridge: %w", err)
	}
	res.WorkerProxyURL = ack.ProxyURL
	res.WorkerSocks5URL = ack.Socks5URL
	return nil
}

// refreshTaskExecutionScope recomputes the task's effective scope after an
// operator edit and publishes the new revision to both bound agents. A failed
// push releases the reservation: leaving an old, broader scope live after a
// narrowing edit would be a fail-open outcome.
func (s *Server) refreshTaskExecutionScope(
	ctx context.Context, taskID int64, actor, reason string,
) error {
	store := s.taskExecutionStore()
	if store == nil {
		return nil
	}
	binding, err := store.GetBinding(ctx, taskID)
	if errors.Is(err, db.ErrTaskExecutionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if binding.Reservation == nil || binding.TunnelID == "" {
		return nil
	}
	scope, err := store.CurrentScope(ctx, taskID)
	if err != nil {
		s.pauseTaskExecutionAfterScopeFailure(taskID, "scope update could not be computed: "+err.Error())
		return err
	}
	if len(scope.Domains) == 0 && len(scope.CIDRs) == 0 {
		err := fmt.Errorf("%w: task scope is empty after the edit", db.ErrTaskExecutionInvalid)
		s.pauseTaskExecutionAfterScopeFailure(taskID, err.Error())
		return err
	}
	missing, err := store.TunnelReachabilityGaps(ctx, binding.TunnelID, scope)
	if err != nil {
		s.pauseTaskExecutionAfterScopeFailure(taskID, "reachability check failed: "+err.Error())
		return err
	}
	if len(missing) > 0 {
		err := fmt.Errorf(
			"%w: tunnel has no fresh reachability evidence for %s",
			db.ErrTaskExecutionNotReady, strings.Join(missing, ", "),
		)
		s.pauseTaskExecutionAfterScopeFailure(taskID, err.Error())
		return err
	}
	update, err := store.UpdateActiveScope(ctx, taskID, scope, actor, reason)
	if err != nil {
		s.pauseTaskExecutionAfterScopeFailure(taskID, "scope revision write failed: "+err.Error())
		return err
	}
	if err := s.pushTaskScopeUpdate(ctx, update); err != nil {
		s.pauseTaskExecutionAfterScopeFailure(taskID, "scope update was not acknowledged: "+err.Error())
		return err
	}
	return nil
}

func (s *Server) pushTaskScopeUpdate(ctx context.Context, update *db.TaskScopeUpdate) error {
	if update == nil {
		return fmt.Errorf("%w: scope update is missing", db.ErrEgressReservation)
	}
	taskID := strconv.FormatInt(update.TaskID, 10)
	send := func(nodeID, role string) (link.EgressAck, error) {
		requestID := uuid.NewString()
		msg := link.ScopeUpdate{
			Type: link.ControlScopeUpdate, RequestID: requestID,
			TaskID: taskID, CompanyID: update.CompanyID,
			ScopeRevision: update.Revision,
			ScopeDomains:  update.Scope.Domains, ScopeCIDRs: update.Scope.CIDRs,
		}
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ack, err := s.sendAgentControlWait(waitCtx, nodeID, requestID, msg)
		cancel()
		if err != nil {
			return ack, fmt.Errorf("%s scope update: %w", role, err)
		}
		if ack.Status != "applied" {
			return ack, fmt.Errorf("%s scope update status %q", role, ack.Status)
		}
		return ack, nil
	}
	if update.WorkerID != "" {
		if _, err := send(update.WorkerID, "worker"); err != nil {
			return err
		}
	}
	_, err := send(update.TunnelID, "tunnel")
	return err
}

func (s *Server) pauseTaskExecutionAfterScopeFailure(taskID int64, reason string) {
	store := s.taskExecutionStore()
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	log.Printf("[egress] task=%d scope update failed, releasing reservation: %s", taskID, reason)
	if binding, err := store.GetBinding(ctx, taskID); err == nil && binding.Reservation != nil {
		taskIDStr := strconv.FormatInt(taskID, 10)
		release := link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: binding.Reservation.ReservationID, TaskID: taskIDStr,
			Reason: truncateProbeReason(reason),
		}
		if binding.WorkerID != "" {
			_ = s.sendAgentControl(binding.WorkerID, "", release)
		}
		if binding.TunnelID != "" {
			_ = s.sendAgentControl(binding.TunnelID, "", release)
		}
	}
	if err := store.FailClosedScopeUpdate(ctx, taskID, reason); err != nil {
		log.Printf("[egress] task=%d pause after scope failure: %v", taskID, err)
		return
	}
	s.localEgress.unregister(taskID, "")
}

func (s *Server) taskExecutionRelease(w http.ResponseWriter, r *http.Request) {
	store := s.taskExecutionStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeProxyBody(w, r, &body) {
			return
		}
	}
	binding, err := store.GetBinding(r.Context(), taskID)
	if err == nil && binding.Reservation != nil {
		taskIDStr := strconv.FormatInt(taskID, 10)
		release := link.EgressRelease{
			Type: link.ControlEgressRelease, RequestID: uuid.NewString(),
			ReservationID: binding.Reservation.ReservationID, TaskID: taskIDStr,
			Reason: body.Reason,
		}
		if binding.WorkerID != "" {
			_ = s.sendAgentControl(binding.WorkerID, "", release)
		}
		if binding.TunnelID != "" {
			_ = s.sendAgentControl(binding.TunnelID, "", release)
		}
	}
	if err := store.Release(r.Context(), taskID, s.approver(r), body.Reason); err != nil {
		writeTaskExecutionError(w, err)
		return
	}
	s.localEgress.unregister(taskID, "")
	writeJSON(w, http.StatusOK, map[string]any{"released": true})
}

// taskVerifyCheck is one plane of the task execution self-test.
type taskVerifyCheck struct {
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	Skipped    bool   `json:"skipped,omitempty"`
	Detail     string `json:"detail"`
	DurationMS int64  `json:"duration_ms"`
}

type taskVerifyResponse struct {
	TaskID   int64             `json:"task_id"`
	WorkerID string            `json:"worker_runner_id,omitempty"`
	TunnelID string            `json:"egress_runner_id,omitempty"`
	Plane    string            `json:"execution_plane"`
	OK       bool              `json:"ok"`
	Checks   []taskVerifyCheck `json:"checks"`
}

// taskExecutionVerify exercises the bound task path from the panel outward:
// exec runs a command through the worker link, taskfs round-trips a marker and
// reads it back from inside the task container, and egress fetches probe_url
// through the frozen scope. A failed check is reported in the payload instead
// of as an HTTP error so an operator sees which plane broke.
func (s *Server) taskExecutionVerify(w http.ResponseWriter, r *http.Request) {
	store := s.taskExecutionStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if s.sandboxClient == nil {
		writeErr(w, http.StatusConflict, "sandbox runner is not configured")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var body struct {
		ProbeURL       string `json:"probe_url"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeProxyBody(w, r, &body) {
			return
		}
	}
	timeout := body.TimeoutSeconds
	if timeout <= 0 {
		timeout = 30
	}
	if timeout > 120 {
		timeout = 120
	}
	probeURL := strings.TrimSpace(body.ProbeURL)
	if probeURL != "" {
		u, perr := url.Parse(probeURL)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			writeErr(w, http.StatusBadRequest, "probe_url must be an absolute http(s) URL")
			return
		}
	}
	route, err := store.ExecutionRoute(r.Context(), taskID)
	if err != nil {
		writeTaskExecutionError(w, err)
		return
	}
	if route.Reservation == nil {
		writeErr(w, http.StatusConflict, "task has no active execution binding; run preflight first")
		return
	}
	scope := route.Reservation.Scope
	taskIDStr := strconv.FormatInt(taskID, 10)
	runCtx, cancel := context.WithTimeout(r.Context(), time.Duration(3*timeout+15)*time.Second)
	defer cancel()

	exec := func(argv []string, env map[string]string, timeoutMS int) sandbox.ExecResponse {
		start := time.Now()
		resp, err := s.sandboxClient.Exec(runCtx, taskIDStr, sandbox.ExecRequest{
			Argv: argv, Workdir: "/workspace", TimeoutMS: timeoutMS, Env: env,
			ScopeDomains: scope.Domains, ScopeCIDRs: scope.CIDRs,
		})
		if err != nil {
			resp.Stderr = strings.TrimSpace(resp.Stderr + " " + err.Error())
		}
		if resp.DurationMS == 0 {
			resp.DurationMS = time.Since(start).Milliseconds()
		}
		return resp
	}

	out := taskVerifyResponse{
		TaskID: taskID, WorkerID: route.WorkerID, TunnelID: "",
		Plane: "panel", Checks: []taskVerifyCheck{},
	}
	if out.WorkerID != "" {
		out.Plane = "runner"
	}
	if binding, berr := store.GetBinding(r.Context(), taskID); berr == nil {
		out.TunnelID = binding.TunnelID
	}

	execCheck := func(name, detail string, ok bool, started time.Time) {
		out.Checks = append(out.Checks, taskVerifyCheck{
			Name: name, OK: ok, Detail: detail,
			DurationMS: time.Since(started).Milliseconds(),
		})
	}

	started := time.Now()
	resp := exec([]string{"bash", "-c", "id; pwd"}, nil, timeout*1000)
	execOK := resp.ExitCode == 0 && strings.Contains(resp.Stdout, "uid=") &&
		strings.Contains(resp.Stdout, "/workspace")
	detail := strings.TrimSpace(resp.Stdout)
	if !execOK {
		detail = strings.TrimSpace(detail + " " + resp.Stderr)
	}
	if detail == "" {
		detail = "no output"
	}
	execCheck("exec", truncateProbeReason(detail), execOK, started)

	started = time.Now()
	if provider, ok := s.sandboxClient.(TaskFSProvider); ok {
		fsClient, ferr := provider.TaskFS(runCtx, taskIDStr)
		switch {
		case ferr != nil:
			execCheck("taskfs", ferr.Error(), false, started)
		case fsClient == nil:
			out.Checks = append(out.Checks, taskVerifyCheck{
				Name: "taskfs", OK: true, Skipped: true,
				Detail:     "panel-local task; TaskFS is the panel workspace",
				DurationMS: time.Since(started).Milliseconds(),
			})
		default:
			nonce := "taskfs-" + uuid.NewString()
			marker := ".suncrow/verify.txt"
			fsErr := fsClient.MkdirAll(runCtx, ".suncrow", 0o755)
			if fsErr == nil {
				fsErr = fsClient.WriteFile(runCtx, marker, []byte(nonce), 0o600)
			}
			if fsErr != nil {
				execCheck("taskfs", fsErr.Error(), false, started)
			} else if data, rerr := fsClient.ReadFile(runCtx, marker); rerr != nil || string(data) != nonce {
				execCheck("taskfs", "TaskFS read-back mismatch", false, started)
			} else {
				cat := exec([]string{"bash", "-c", "cat /workspace/" + marker}, nil, timeout*1000)
				ok := cat.ExitCode == 0 && strings.TrimSpace(cat.Stdout) == nonce
				if !ok {
					execCheck("taskfs", "marker written through TaskFS is not visible at /workspace: "+
						truncateProbeReason(strings.TrimSpace(cat.Stdout+" "+cat.Stderr)), false, started)
				} else {
					execCheck("taskfs", "TaskFS write is readable at /workspace", true, started)
				}
			}
		}
	} else {
		out.Checks = append(out.Checks, taskVerifyCheck{
			Name: "taskfs", OK: true, Skipped: true, Detail: "TaskFS is not provided by this runner",
			DurationMS: time.Since(started).Milliseconds(),
		})
	}

	if probeURL != "" {
		started = time.Now()
		// The runner rejects reserved SUNCROW_* env keys, so inline the URL as a
		// single-quoted shell word instead of passing it through Env.
		quoted := "'" + strings.ReplaceAll(probeURL, "'", `'\''`) + "'"
		script := `code=$(curl -sS --max-time 15 -o /tmp/suncrow-verify.out -w '%{http_code}' ` + quoted + `); ` +
			`echo "HTTP:$code"; head -c 400 /tmp/suncrow-verify.out`
		egress := exec([]string{"bash", "-c", script}, nil, timeout*1000)
		line := strings.TrimSpace(egress.Stdout)
		ok := false
		if code, _, found := strings.Cut(line, "\n"); found || code != "" {
			ok = strings.HasPrefix(code, "HTTP:2") || strings.HasPrefix(code, "HTTP:3")
		}
		detail := line
		if !ok {
			detail = strings.TrimSpace(line + " " + egress.Stderr)
		}
		if detail == "" {
			detail = "no output"
		}
		execCheck("egress", truncateProbeReason(detail), ok, started)
	} else {
		out.Checks = append(out.Checks, taskVerifyCheck{
			Name: "egress", OK: true, Skipped: true, Detail: "no probe_url supplied",
		})
	}

	out.OK = true
	for _, check := range out.Checks {
		if !check.OK {
			out.OK = false
		}
	}
	if s.m != nil && s.m.pg != nil {
		_ = s.m.pg.RecordUserAudit(nil, s.approver(r), "proxy.exec.verify",
			fmt.Sprintf("task:%d", taskID), nil,
			map[string]any{
				"ok": out.OK, "execution_plane": out.Plane,
				"worker_runner_id": out.WorkerID, "egress_runner_id": out.TunnelID,
				"probe_url": probeURL,
			}, clientIP(r, s.trustedProxies))
	}
	writeJSON(w, http.StatusOK, out)
}

// reinstallTunnelReservations replays active reservations after a tunnel
// reconnects. Token hashes and scope are sufficient for the tunnel; the
// plaintext token is only needed by the worker.
func (s *Server) reinstallTunnelReservations(tunnelID string) {
	store := s.taskExecutionStore()
	if store == nil {
		return
	}
	loadCtx, loadCancel := context.WithTimeout(context.Background(), 10*time.Second)
	records, err := store.ActiveReservationsForTunnel(loadCtx, tunnelID)
	loadCancel()
	if err != nil {
		log.Printf("[agent-link] tunnel=%s reservation reinstall: %v", tunnelID, err)
		return
	}
	for _, record := range records {
		if record.TokenHash == "" {
			continue
		}
		requestID := uuid.NewString()
		msg := link.EgressPrepare{
			Type: link.ControlEgressPrepare, RequestID: requestID,
			ReservationID: record.ReservationID,
			TaskID:        strconv.FormatInt(record.TaskID, 10),
			CompanyID:     record.CompanyID, ScopeRevision: record.ScopeRevision,
			ScopeDomains: record.Scope.Domains, ScopeCIDRs: record.Scope.CIDRs,
			TokenHash: record.TokenHash, ExpiresAt: record.ExpiresAt,
			MaxStreams: record.MaxStreams,
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := s.sendAgentControlWait(waitCtx, tunnelID, requestID, msg)
		waitCancel()
		if err != nil {
			log.Printf("[agent-link] tunnel=%s reinstall reservation=%s: %v",
				tunnelID, record.ReservationID, err)
		}
	}
	workers, err := store.PausedWorkersForTunnel(context.Background(), tunnelID)
	if err != nil {
		log.Printf("[agent-link] tunnel=%s paused worker scan: %v", tunnelID, err)
		return
	}
	for _, workerID := range workers {
		go s.recoverWorkerReservations(workerID)
	}
}

// workerRecoverMu serializes restore scans so a worker attach and a tunnel
// attach racing each other cannot preflight the same task twice.
var workerRecoverMu sync.Mutex

// recoverWorkerReservations re-creates reservations for tasks paused by this
// worker's link drop. It deliberately does not persist or reuse the previous
// plaintext token: preflight re-checks authorization, reachability and
// capacity, issues a fresh token, and installs it on the same worker/tunnel
// pair. The task stays paused; an operator resume is still required.
func (s *Server) recoverWorkerReservations(workerID string) {
	workerRecoverMu.Lock()
	defer workerRecoverMu.Unlock()
	store := s.taskExecutionStore()
	if store == nil {
		return
	}
	if s.agentLinkFor(workerID) == nil {
		return
	}
	loadCtx, loadCancel := context.WithTimeout(context.Background(), 10*time.Second)
	tasks, err := store.PausedTasksForWorker(loadCtx, workerID)
	loadCancel()
	if err != nil {
		log.Printf("[agent-link] worker=%s paused task scan: %v", workerID, err)
		return
	}
	if len(tasks) == 0 {
		return
	}
	recovered := 0
	for _, task := range tasks {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		result, err := store.Preflight(ctx, task.TaskID, db.TaskPreflightRequest{
			WorkerID: workerID,
			TunnelID: task.TunnelID,
		}, "agent-link-auto-recover")
		if err == nil {
			err = s.installEgressReservation(ctx, result)
		}
		if err != nil {
			log.Printf("[agent-link] worker=%s task=%d reservation restore failed: %v", workerID, task.TaskID, err)
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if rerr := store.RevokeActiveReservation(cleanupCtx, task.TaskID, "agent-link-auto-recover", "automatic reservation restore failed"); rerr != nil {
				log.Printf("[agent-link] worker=%s task=%d restore cleanup: %v", workerID, task.TaskID, rerr)
			}
			cleanupCancel()
			cancel()
			continue
		}
		cancel()
		recovered++
	}
	log.Printf("[agent-link] worker=%s restored %d/%d paused task reservation(s)", workerID, recovered, len(tasks))
}
