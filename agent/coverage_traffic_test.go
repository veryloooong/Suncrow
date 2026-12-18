package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/traffic"
)

func TestCheckCitedTraffic(t *testing.T) {
	const (
		ownID   = "1700000000-0001"
		otherID = "1700000000-0002"
		longID  = "1700000000-12345"
		harID   = "har-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	cases := []struct {
		name      string
		taskID    int64
		ctxTaskID int64
		texts     []string
		check     func(context.Context, int64, string) (bool, error)
		wantErr   string
		wantCalls int
	}{
		{
			name:  "no cited id needs no checker",
			texts: []string{"cross-tenant GET returned 403", "static asset"},
		},
		{
			name:   "own id accepted once",
			taskID: 42,
			texts:  []string{"GET https://app.test/a traffic " + ownID + " and again " + ownID},
			check: func(_ context.Context, taskID int64, trafficID string) (bool, error) {
				return taskID == 42 && trafficID == ownID, nil
			},
			wantCalls: 1,
		},
		{
			name:      "task id falls back to run info",
			taskID:    0,
			ctxTaskID: 42,
			texts:     []string{"evidence " + ownID},
			check: func(_ context.Context, taskID int64, trafficID string) (bool, error) {
				return taskID == 42 && trafficID == ownID, nil
			},
			wantCalls: 1,
		},
		{
			name:   "multiple ids deduplicated across text fields",
			taskID: 42,
			texts:  []string{"evidence " + ownID, "reason " + ownID + " and " + otherID},
			check: func(_ context.Context, _ int64, trafficID string) (bool, error) {
				return trafficID == ownID || trafficID == otherID, nil
			},
			wantCalls: 2,
		},
		{
			name:      "five digit sequence id recognized",
			taskID:    42,
			texts:     []string{"traffic_id=" + longID},
			check:     func(_ context.Context, _ int64, trafficID string) (bool, error) { return trafficID == longID, nil },
			wantCalls: 1,
		},
		{
			name:      "har id recognized",
			taskID:    42,
			texts:     []string{"imported " + harID},
			check:     func(_ context.Context, _ int64, trafficID string) (bool, error) { return trafficID == harID, nil },
			wantCalls: 1,
		},
		{
			name:      "missing id rejected",
			taskID:    42,
			texts:     []string{"evidence " + ownID},
			check:     func(context.Context, int64, string) (bool, error) { return false, nil },
			wantErr:   "not recorded for this task",
			wantCalls: 1,
		},
		{
			name:      "invalid later id rejects whole claim",
			taskID:    42,
			texts:     []string{"evidence " + ownID + " " + otherID},
			check:     func(_ context.Context, _ int64, trafficID string) (bool, error) { return trafficID == ownID, nil },
			wantErr:   otherID,
			wantCalls: 2,
		},
		{
			name:      "checker error wraps and rejects",
			taskID:    42,
			texts:     []string{"evidence " + ownID},
			check:     func(context.Context, int64, string) (bool, error) { return false, errors.New("capture store offline") },
			wantErr:   "capture store offline",
			wantCalls: 1,
		},
		{
			name:    "missing task context rejects",
			texts:   []string{"evidence " + ownID},
			check:   func(context.Context, int64, string) (bool, error) { return true, nil },
			wantErr: "task context is missing",
		},
		{
			name:    "missing checker rejects",
			taskID:  42,
			texts:   []string{"evidence " + ownID},
			wantErr: "no task traffic checker",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts := NewToolSet(nil, "worker-1")
			ts.SetTaskID(c.taskID)
			ts.SetTaskTrafficChecker(c.check)
			ctx := context.Background()
			if c.ctxTaskID > 0 {
				ctx = WithRunInfo(ctx, RunInfo{TaskID: c.ctxTaskID})
			}
			calls := 0
			if c.check != nil {
				orig := c.check
				ts.SetTaskTrafficChecker(func(ctx context.Context, taskID int64, trafficID string) (bool, error) {
					calls++
					return orig(ctx, taskID, trafficID)
				})
			}
			err := ts.checkCitedTraffic(ctx, c.texts...)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("checkCitedTraffic error = %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("checkCitedTraffic error = %v, want substring %q", err, c.wantErr)
			}
			if calls != c.wantCalls {
				t.Fatalf("checker calls = %d, want %d", calls, c.wantCalls)
			}
		})
	}
}

func TestRecordCoverageValidatesTaskTrafficOwnership(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	task, err := d.CreateTaskWithOptions("coverage traffic ownership", "verify cited capture id belongs to this task", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })

	tr, err := traffic.Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	const (
		ownID     = "1700000000-0001"
		otherID   = "1700000000-0002"
		unownedID = "1700000000-0003"
		missingID = "1700000000-9999"
	)
	ownTask := strconv.FormatInt(task.ID, 10)
	otherTask := strconv.FormatInt(task.ID+1000000, 10)
	seed := func(id, taskID string) {
		t.Helper()
		if _, err := tr.DB().Exec(`INSERT INTO exchanges(id,ts,host,method,url_template,url,status,content_type,req_len,resp_len,path,task_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, 1700000000, "app.example.test", "GET", "/check", "https://app.example.test/check", 403, "text/plain", 0, 0, "", taskID); err != nil {
			t.Fatal(err)
		}
	}
	seed(ownID, ownTask)
	seed(otherID, otherTask)
	seed(unownedID, "")

	broken, err := traffic.Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := broken.Close(); err != nil {
		t.Fatal(err)
	}

	newTS := func(check func(context.Context, int64, string) (bool, error)) *ToolSet {
		ts := NewToolSet(d.Exploration(task.ExplorationID), "worker-1")
		ts.SetTaskID(task.ID)
		ts.SetAssetStore(d.Assets(), d.Companies())
		ts.SetTaskTrafficChecker(check)
		return ts
	}
	counts := func() (facts, ledger, history int) {
		t.Helper()
		if err := d.QueryRow(`SELECT
  (SELECT COUNT(*) FROM exploration_nodes WHERE exploration_id=$1 AND kind='fact' AND state<>'origin'),
  (SELECT COUNT(*) FROM coverage_ledger WHERE task_id=$2),
  (SELECT COUNT(*) FROM coverage_ledger_history WHERE task_id=$2)`, task.ExplorationID, task.ID).Scan(&facts, &ledger, &history); err != nil {
			t.Fatal(err)
		}
		return
	}
	coverInput := func(surface, riskArea, outcome, evidence, reason string, artifact map[string]any) string {
		t.Helper()
		in := map[string]any{
			"surface": surface, "risk_area": riskArea, "outcome": outcome,
			"evidence": evidence, "reason": reason,
		}
		if artifact != nil {
			in["discovery_artifact"] = artifact
		}
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	fullArtifact := map[string]any{
		"wordlist_run":            map[string]any{"wordlist": "skills/api-recon/wordlists/api.txt", "entries_tested": 120},
		"nested_paths":            []string{"/api/v1/users"},
		"parameters_tested":       []string{"id"},
		"method_matrix":           []string{"GET", "POST"},
		"static_docs_js_reviewed": []string{"/docs"},
	}

	// A cited id that belongs to this task is accepted.
	res := callGuardTool(t, newTS(tr.ExchangeExistsForTask).recordCoverage(),
		coverInput("https://app.example.test/check", "idor", db.OutcomeNoIssueFound, "403 in traffic "+ownID, "", nil))
	if res.IsError {
		t.Fatalf("own traffic rejected: %s", res.Flatten())
	}
	facts, ledger, history := counts()
	if ledger != 1 || history != 1 {
		t.Fatalf("accepted write counts facts=%d ledger=%d history=%d", facts, ledger, history)
	}

	rejects := []struct {
		name     string
		ts       *ToolSet
		evidence string
		reason   string
		artifact map[string]any
		want     string
	}{
		{"missing", newTS(tr.ExchangeExistsForTask), "traffic " + missingID, "", nil, "not recorded for this task"},
		{"cross task", newTS(tr.ExchangeExistsForTask), "traffic " + otherID, "", nil, "not recorded for this task"},
		{"unowned", newTS(tr.ExchangeExistsForTask), "", "reason cites " + unownedID, nil, "not recorded for this task"},
		{"store error", newTS(broken.ExchangeExistsForTask), "traffic " + ownID, "", nil, "cannot verify cited traffic id " + ownID},
		{"checker missing", newTS(nil), "traffic " + ownID, "", nil, "no task traffic checker"},
		{"before discovery fact", newTS(tr.ExchangeExistsForTask), "traffic " + missingID, "", fullArtifact, "not recorded for this task"},
	}
	for _, c := range rejects {
		beforeFacts, beforeLedger, beforeHistory := counts()
		surface, riskArea := "https://app.example.test/check", "idor"
		if c.artifact != nil {
			surface, riskArea = "https://app.example.test/", "route_discovery"
		}
		res := callGuardTool(t, c.ts.recordCoverage(),
			coverInput(surface, riskArea, db.OutcomeNoIssueFound, c.evidence, c.reason, c.artifact))
		if !res.IsError || !strings.Contains(res.Flatten(), c.want) {
			t.Fatalf("%s: error=%v result=%s, want %q", c.name, res.IsError, res.Flatten(), c.want)
		}
		afterFacts, afterLedger, afterHistory := counts()
		if afterFacts != beforeFacts || afterLedger != beforeLedger || afterHistory != beforeHistory {
			t.Fatalf("%s: rejected write changed counts: facts %d→%d ledger %d→%d history %d→%d",
				c.name, beforeFacts, afterFacts, beforeLedger, afterLedger, beforeHistory, afterHistory)
		}
	}

	// A discovery claim that cites own-issued traffic still writes the fact and
	// ledger entry once verification passes.
	res = callGuardTool(t, newTS(tr.ExchangeExistsForTask).recordCoverage(),
		coverInput("https://app.example.test/", "route_discovery", db.OutcomeNoIssueFound, "wordlist capture "+ownID, "", fullArtifact))
	if res.IsError {
		t.Fatalf("valid discovery coverage rejected: %s", res.Flatten())
	}
	facts, ledger, history = counts()
	if facts != 1 || ledger != 2 || history != 2 {
		t.Fatalf("expected fact + second ledger/history row, got facts=%d ledger=%d history=%d", facts, ledger, history)
	}
}
