package db

import (
	"errors"
	"testing"
)

func newFindingCaseTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func newFindingCaseTask(t *testing.T, d *DB, mode string, sources ...int64) *Task {
	t.Helper()
	task, err := d.CreateTaskWithOptions("finding case test", "group related findings", TaskCreateOptions{
		TaskMode:      mode,
		SourceTaskIDs: sources,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupErr(t, "delete task", d.DeleteTask(task.ID)) })
	return task
}

func addCaseTestFinding(t *testing.T, d *DB, taskID int64, tag string) int64 {
	t.Helper()
	id, err := d.AddFinding(taskID, 0, "sqli", "SQL injection "+tag, SeverityHigh,
		"summary for "+tag, "evidence for "+tag, "worker", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := d.DeleteFinding(id)
		cleanupErr(t, "delete finding", err)
	})
	return id
}

func TestFindingCaseCreateMergeBlocksAndOriginalFindingsUntouched(t *testing.T) {
	d := newFindingCaseTestDB(t)
	task := newFindingCaseTask(t, d, TaskModeGoal)
	f1 := addCaseTestFinding(t, d, task.ID, "one")
	f2 := addCaseTestFinding(t, d, task.ID, "two")
	f3 := addCaseTestFinding(t, d, task.ID, "three")
	f4 := addCaseTestFinding(t, d, task.ID, "four")

	before, err := d.GetFinding(f1)
	if err != nil || before == nil {
		t.Fatalf("read original finding: %v", err)
	}

	c, err := d.CreateFindingCase(task.ID, "Shared SQLi root cause", "same query builder", SeverityCritical, "alice", []int64{f1, f2})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	if c.State != FindingCaseActive || c.ReportVersion != 1 || len(c.Members) != 2 {
		t.Fatalf("unexpected new case: %+v", c)
	}
	if c.Severity != SeverityCritical {
		t.Fatalf("explicit severity not persisted: %q", c.Severity)
	}

	if _, err := d.CreateFindingCase(task.ID, "dup", "", "", "alice", []int64{f1, f3}); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("creating a case with an already-membered finding: err=%v, want ErrFindingCaseConflict", err)
	}

	merged, err := d.MergeIntoFindingCase(task.ID, c.ID, []int64{f3}, "alice")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if len(merged.Members) != 3 {
		t.Fatalf("merged members=%d, want 3", len(merged.Members))
	}

	if _, err := d.CreateFindingCase(task.ID, "another", "", "", "alice", []int64{f3, f4}); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("a finding must belong to at most one case: err=%v", err)
	}

	detached, err := d.DetachFindingFromCase(task.ID, c.ID, f1, "different sink, not the same root cause", "bob")
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if detached.State != FindingCaseActive || len(detached.Members) != 2 {
		t.Fatalf("case after detach: %+v", detached)
	}
	if _, err := d.MergeIntoFindingCase(task.ID, c.ID, []int64{f1}, "bob"); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("detached pair merge err=%v, want permanent block conflict", err)
	}
	if _, err := d.CreateFindingCase(task.ID, "blocked pair", "", "", "bob", []int64{f1, f3}); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("detached pair create err=%v, want permanent block conflict", err)
	}

	mapping, err := d.FindingCaseIDsByFindingIDs([]int64{f1, f2, f3, f4, 0, -1})
	if err != nil {
		t.Fatalf("batch lookup: %v", err)
	}
	if mapping[f1] != 0 || mapping[f2] != c.ID || mapping[f3] != c.ID || mapping[f4] != 0 {
		t.Fatalf("case id mapping = %+v, want f2/f3 -> %d and f1/f4 absent", mapping, c.ID)
	}

	after, err := d.GetFinding(f1)
	if err != nil || after == nil {
		t.Fatalf("re-read original finding: %v", err)
	}
	if after.Severity != before.Severity || after.Status != before.Status ||
		after.Summary != before.Summary || after.Evidence != before.Evidence {
		t.Fatalf("finding case mutated original finding:\nbefore=%+v\nafter=%+v", before, after)
	}
}

func TestFindingCaseDissolvesBelowTwoMembersAndReleasesFindings(t *testing.T) {
	d := newFindingCaseTestDB(t)
	task := newFindingCaseTask(t, d, TaskModeGoal)
	f1 := addCaseTestFinding(t, d, task.ID, "one")
	f2 := addCaseTestFinding(t, d, task.ID, "two")
	f3 := addCaseTestFinding(t, d, task.ID, "three")
	f4 := addCaseTestFinding(t, d, task.ID, "four")

	c, err := d.CreateFindingCase(task.ID, "pair", "", "", "alice", []int64{f1, f2})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	dissolved, err := d.DetachFindingFromCase(task.ID, c.ID, f1, "independent", "alice")
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if dissolved.State != FindingCaseDissolved {
		t.Fatalf("state=%q, want dissolved with fewer than two members", dissolved.State)
	}
	if len(dissolved.Members) != 0 {
		t.Fatalf("dissolved case still holds members: %+v", dissolved.Members)
	}
	var memberRows int
	if err := d.QueryRow(`SELECT COUNT(*) FROM finding_case_members WHERE case_id=$1`, c.ID).Scan(&memberRows); err != nil {
		t.Fatal(err)
	}
	if memberRows != 0 {
		t.Fatalf("dissolved case left %d membership rows", memberRows)
	}
	if id, err := d.FindingCaseIDForFinding(f1); err != nil || id != 0 {
		t.Fatalf("detached finding still mapped: id=%d err=%v", id, err)
	}
	if id, err := d.FindingCaseIDForFinding(f2); err != nil || id != 0 {
		t.Fatalf("dissolved case still holds remaining finding: id=%d err=%v", id, err)
	}

	if _, err := d.MergeIntoFindingCase(task.ID, c.ID, []int64{f4}, "alice"); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("merge into dissolved case err=%v, want ErrFindingCaseConflict", err)
	}
	// f2 was released by dissolution, so it may join a new case with an unrelated finding.
	reused, err := d.CreateFindingCase(task.ID, "new pairing", "", "", "alice", []int64{f2, f3})
	if err != nil {
		t.Fatalf("reuse released finding: %v", err)
	}
	if reused.ID == c.ID || len(reused.Members) != 2 {
		t.Fatalf("unexpected replacement case: %+v", reused)
	}
}

func TestFindingCaseReportVersionAndReviewDowngrade(t *testing.T) {
	d := newFindingCaseTestDB(t)
	task := newFindingCaseTask(t, d, TaskModeGoal)
	f1 := addCaseTestFinding(t, d, task.ID, "one")
	f2 := addCaseTestFinding(t, d, task.ID, "two")
	f3 := addCaseTestFinding(t, d, task.ID, "three")

	c, err := d.CreateFindingCase(task.ID, "case", "initial", SeverityHigh, "alice", []int64{f1, f2})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}

	updated, err := d.UpdateFindingCaseReport(task.ID, c.ID, 1, "unified title", "unified summary", SeverityCritical, "# unified report", "alice")
	if err != nil {
		t.Fatalf("update report: %v", err)
	}
	if updated.ReportVersion != 2 || updated.Report != "# unified report" || updated.Severity != SeverityCritical {
		t.Fatalf("unexpected updated case: %+v", updated)
	}
	if _, err := d.UpdateFindingCaseReport(task.ID, c.ID, 1, "stale", "", "", "", "bob"); !errors.Is(err, ErrFindingCaseVersionConflict) {
		t.Fatalf("stale version err=%v, want ErrFindingCaseVersionConflict", err)
	}
	if _, err := d.UpdateFindingCaseReport(task.ID, 999999999, 1, "missing", "", "", "", "bob"); !errors.Is(err, ErrFindingCaseNotFound) {
		t.Fatalf("missing case err=%v, want ErrFindingCaseNotFound", err)
	}

	downgraded, err := d.RecordFindingCaseReview(task.ID, c.ID, f1, FindingCaseDecisionMerged, "looks similar", "", "alice")
	if err != nil {
		t.Fatalf("review downgrade: %v", err)
	}
	if downgraded.Decision != FindingCaseDecisionIndependent {
		t.Fatalf("merged without root-cause evidence was not downgraded: %+v", downgraded)
	}
	merged, err := d.RecordFindingCaseReview(task.ID, c.ID, f2, FindingCaseDecisionMerged,
		"both reach the same unsafe ORM query builder", "same query builder call with unescaped tenant input in /api/a and /api/b", "alice")
	if err != nil {
		t.Fatalf("merged review: %v", err)
	}
	if merged.Decision != FindingCaseDecisionMerged {
		t.Fatalf("review with reason+evidence = %q, want merged", merged.Decision)
	}
	if _, err := d.RecordFindingCaseReview(task.ID, c.ID, f3, FindingCaseDecisionMerged, "x", "y", "alice"); !errors.Is(err, ErrFindingCaseConflict) {
		t.Fatalf("review of non-member err=%v, want ErrFindingCaseConflict", err)
	}
	if _, err := d.RecordFindingCaseReview(task.ID, 999999999, f1, FindingCaseDecisionIndependent, "", "", "alice"); !errors.Is(err, ErrFindingCaseNotFound) {
		t.Fatalf("review missing case err=%v, want ErrFindingCaseNotFound", err)
	}

	full, err := d.GetFindingCase(task.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Events) == 0 || len(full.Reviews) != 2 {
		t.Fatalf("case history missing: events=%d reviews=%d", len(full.Events), len(full.Reviews))
	}
	listed, err := d.ListFindingCases(task.ID, 10)
	if err != nil || len(listed) != 1 || listed[0].ID != c.ID {
		t.Fatalf("list cases = %+v, err=%v", listed, err)
	}
}

func TestFindingCaseTriageScopeUsesOwnAndDirectSourceFindings(t *testing.T) {
	d := newFindingCaseTestDB(t)
	source := newFindingCaseTask(t, d, TaskModeGoal)
	unrelated := newFindingCaseTask(t, d, TaskModeGoal)
	triage := newFindingCaseTask(t, d, TaskModeTriage, source.ID)

	s1 := addCaseTestFinding(t, d, source.ID, "source-one")
	s2 := addCaseTestFinding(t, d, source.ID, "source-two")
	u1 := addCaseTestFinding(t, d, unrelated.ID, "unrelated-one")

	c, err := d.CreateFindingCase(triage.ID, "source findings", "", "", "triage", []int64{s1, s2})
	if err != nil {
		t.Fatalf("triage case over direct source findings: %v", err)
	}
	if c.TaskID != triage.ID {
		t.Fatalf("case task id=%d, want triage task %d", c.TaskID, triage.ID)
	}
	if owner, err := d.FindingCaseTaskID(c.ID); err != nil || owner != triage.ID {
		t.Fatalf("FindingCaseTaskID=%d err=%v, want %d", owner, err, triage.ID)
	}

	if _, err := d.CreateFindingCase(triage.ID, "unrelated", "", "", "triage", []int64{s1, u1}); !errors.Is(err, ErrFindingNotFound) {
		t.Fatalf("unrelated finding accepted by triage: err=%v, want ErrFindingNotFound", err)
	}
	// A non-triage task cannot see findings of a source task through case grouping.
	if _, err := d.CreateFindingCase(source.ID, "cross-task", "", "", "alice", []int64{s1, u1}); !errors.Is(err, ErrFindingNotFound) {
		t.Fatalf("cross-task finding accepted by goal task: err=%v, want ErrFindingNotFound", err)
	}
}

func TestFindingCaseInputValidation(t *testing.T) {
	if _, err := distinctPositiveIDs([]int64{1, 0}); !errors.Is(err, ErrFindingCaseInvalid) {
		t.Fatalf("non-positive id err=%v, want ErrFindingCaseInvalid", err)
	}
	if ids, err := distinctPositiveIDs([]int64{3, 1, 3, 2}); err != nil || len(ids) != 3 || ids[0] != 1 || ids[2] != 3 {
		t.Fatalf("distinctPositiveIDs = %+v, err=%v", ids, err)
	}
	if got := maxFindingSeverity([]string{SeverityLow, SeverityCritical, SeverityMedium}); got != SeverityCritical {
		t.Fatalf("maxFindingSeverity=%q, want critical", got)
	}
	if got := maxFindingSeverity(nil); got != "" {
		t.Fatalf("maxFindingSeverity(nil)=%q, want empty", got)
	}
}
