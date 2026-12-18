package db

import (
	"strings"
	"testing"
)

func TestNormalizeRiskAreaAliases(t *testing.T) {
	cases := map[string]string{
		"SQL injection":                     "sqli",
		" SQLi ":                            "sqli",
		"BOLA":                              "idor",
		"broken object level authorization": "idor",
		"Cross-Site Scripting":              "xss",
		"command injection":                 "rce",
		"path traversal":                    "lfi",
		"Server-Side Request Forgery":       "ssrf",
		"custom-class":                      "custom-class",
	}
	for in, want := range cases {
		if got := NormalizeRiskArea(in); got != want {
			t.Errorf("NormalizeRiskArea(%q)=%q, want %q", in, got, want)
		}
	}
	if NormalizeRiskArea(" \n\t ") != "" {
		t.Fatal("blank risk area must normalize to empty")
	}
}

func TestCoverageSurfaceHost(t *testing.T) {
	cases := map[string]string{
		"https://API.Example.com:8443/api/orders?x=1": "api.example.com",
		"GET https://api.example.com/orders":          "api.example.com",
		"api.example.com":                             "api.example.com",
		"10.0.0.5":                                    "10.0.0.5",
		"/api/orders":                                 "",
		"":                                            "",
	}
	for in, want := range cases {
		if got := coverageSurfaceHost(in); got != want {
			t.Errorf("coverageSurfaceHost(%q)=%q, want %q", in, got, want)
		}
	}
}

func TestCoverageFrontierGoalModeNoop(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	task, err := d.CreateTaskWithOptions("goal mode", "g", TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupErr(t, "task", d.DeleteTask(task.ID)) })
	if n, err := d.Assets().SeedCoverageFrontier(task.ID); err != nil || n != 0 {
		t.Fatalf("goal-mode seed = %d, err=%v; want 0", n, err)
	}
	if uncovered, _, blocked, err := d.Assets().CoverageGate(task.ID); err != nil || blocked || uncovered != 0 {
		t.Fatalf("goal-mode gate = %d, blocked=%v, err=%v", uncovered, blocked, err)
	}
}

func TestCoverageFrontierSeedSyncWaiver(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	task, err := d.CreateTaskWithOptions("coverage frontier", "g", TaskCreateOptions{TaskMode: TaskModeCoverage})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupErr(t, "task", d.DeleteTask(task.ID)) })
	as, store := d.Assets(), d.Exploration(task.ExplorationID)
	for _, vc := range []string{"SQL injection", "XSS"} {
		if _, err := store.AddGoal(map[string]any{"text": "test " + vc, "vulnclass": vc}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := as.AddOperatorScope(task.ID, "subdomain", "app.example.com", "approved"); err != nil {
		t.Fatal(err)
	}
	// An unapproved auto scope row must never widen the frontier.
	if _, err := d.Exec(`INSERT INTO task_scope(task_id, kind, domain, source, approved_by_operator) VALUES ($1,'subdomain','auto.example.com','auto',false)`, task.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := as.SeedCoverageFrontier(task.ID); err != nil || n != 2 {
		t.Fatalf("seed = %d, err=%v; want 2 (one surface x two risk classes)", n, err)
	}
	f, err := as.CoverageFrontierState(task.ID, 10)
	if err != nil || f.Mode != TaskModeCoverage || f.Total != 2 || f.Uncovered != 2 {
		t.Fatalf("frontier = %+v, err=%v", f, err)
	}
	if uncovered, sample, blocked, err := as.CoverageGate(task.ID); err != nil || !blocked || uncovered != 2 || len(sample) != 2 {
		t.Fatalf("gate uncovered=%d blocked=%v sample=%d err=%v", uncovered, blocked, len(sample), err)
	}

	// record_coverage syncs the matching cell in the same transaction; aliases fold.
	if err := as.RecordCoverage(task.ID, CoverageEntry{
		Surface: "https://app.example.com/api/orders", RiskArea: "SQL injection",
		Outcome: OutcomeNoIssueFound, Evidence: "fact 1",
	}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := d.QueryRow(`SELECT state FROM coverage_frontier WHERE task_id=$1 AND surface='app.example.com' AND risk_area='sqli'`, task.ID).Scan(&state); err != nil || state != FrontierVerifiedClean {
		t.Fatalf("sqli cell state=%q err=%v, want verified_clean", state, err)
	}
	if uncovered, _, blocked, _ := as.CoverageGate(task.ID); uncovered != 1 || !blocked {
		t.Fatalf("after sqli coverage: uncovered=%d blocked=%v", uncovered, blocked)
	}
	if err := as.RecordCoverage(task.ID, CoverageEntry{
		Surface: "https://app.example.com", RiskArea: "xss",
		Outcome: OutcomeNoIssueFound, Evidence: "fact 2",
	}); err != nil {
		t.Fatal(err)
	}
	if uncovered, _, blocked, _ := as.CoverageGate(task.ID); uncovered != 0 || blocked {
		t.Fatalf("after full coverage: uncovered=%d blocked=%v", uncovered, blocked)
	}

	// Adding an approved scope seeds new cells; a waiver requires a reason and audits.
	if _, err := as.AddOperatorScope(task.ID, "subdomain", "admin.example.com", "approved"); err != nil {
		t.Fatal(err)
	}
	if n, err := as.SeedCoverageFrontier(task.ID); err != nil || n != 2 {
		t.Fatalf("second seed = %d, err=%v; want 2", n, err)
	}
	if _, err := as.WaiveCoverageCell(task.ID, "admin.example.com", "SQL injection", "", "   ", "alice"); err == nil {
		t.Fatal("waiver without a reason must be refused")
	}
	if n, err := as.WaiveCoverageCell(task.ID, "admin.example.com", "SQL injection", "", "out of test window", "alice"); err != nil || n != 1 {
		t.Fatalf("waiver = %d, err=%v", n, err)
	}
	if uncovered, _, blocked, _ := as.CoverageGate(task.ID); uncovered != 1 || !blocked {
		t.Fatalf("after one waiver: uncovered=%d blocked=%v, want 1/true", uncovered, blocked)
	}
	var history int
	if err := d.QueryRow(`SELECT COUNT(*) FROM coverage_frontier_history WHERE task_id=$1 AND new_state='waived' AND changed_by='alice' AND reason='out of test window'`, task.ID).Scan(&history); err != nil || history != 1 {
		t.Fatalf("waiver history=%d err=%v", history, err)
	}

	// A later record_coverage must not downgrade an operator waiver.
	if err := as.RecordCoverage(task.ID, CoverageEntry{
		Surface: "admin.example.com", RiskArea: "sqli", Outcome: OutcomeNoIssueFound, Evidence: "fact 3",
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT state FROM coverage_frontier WHERE task_id=$1 AND surface='admin.example.com' AND risk_area='sqli'`, task.ID).Scan(&state); err != nil || state != FrontierWaived {
		t.Fatalf("waived cell state=%q err=%v, want waived", state, err)
	}
	if strings.TrimSpace(state) == "" {
		t.Fatal("state missing")
	}
}
