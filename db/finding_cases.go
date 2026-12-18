package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

var (
	ErrFindingCaseNotFound        = errors.New("finding case not found")
	ErrFindingCaseVersionConflict = errors.New("finding case report version conflict")
	ErrFindingCaseInvalid         = errors.New("invalid finding case input")
	ErrFindingCaseConflict        = errors.New("finding case conflict")
)

const (
	findingCaseMaxTitle = 300
	findingCaseMaxBody  = 200000
	findingCaseMaxText  = 4000
	findingCaseMaxNote  = 2000
	// FindingCaseMaxMemberBatch bounds one create/merge request so a caller
	// cannot force an unbounded finding lookup or membership insert.
	FindingCaseMaxMemberBatch = 100

	FindingCaseActive    = "active"
	FindingCaseDissolved = "dissolved"

	FindingCaseDecisionMerged      = "merged"
	FindingCaseDecisionIndependent = "independent"
)

type FindingCase struct {
	ID            int64               `json:"id"`
	TaskID        int64               `json:"task_id"`
	Title         string              `json:"title"`
	Summary       string              `json:"summary"`
	Severity      string              `json:"severity"`
	Report        string              `json:"report"`
	ReportVersion int64               `json:"report_version"`
	State         string              `json:"state"`
	CreatedBy     string              `json:"created_by"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
	Members       []FindingCaseMember `json:"members"`
	Events        []FindingCaseEvent  `json:"events,omitempty"`
	Reviews       []FindingCaseReview `json:"reviews,omitempty"`
}

type FindingCaseMember struct {
	FindingID          int64     `json:"finding_id"`
	VulnClass          string    `json:"vulnclass"`
	Name               string    `json:"name"`
	Severity           string    `json:"severity"`
	Summary            string    `json:"summary"`
	Status             string    `json:"status"`
	VerificationStatus string    `json:"verification_status"`
	AddedBy            string    `json:"added_by"`
	AddedAt            time.Time `json:"added_at"`
}

type FindingCaseEvent struct {
	ID        int64          `json:"id"`
	CaseID    int64          `json:"case_id"`
	EventType string         `json:"event_type"`
	Actor     string         `json:"actor"`
	Detail    map[string]any `json:"detail,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type FindingCaseReview struct {
	ID                int64     `json:"id"`
	CaseID            int64     `json:"case_id"`
	FindingID         int64     `json:"finding_id"`
	Decision          string    `json:"decision"`
	Reason            string    `json:"reason"`
	RootCauseEvidence string    `json:"root_cause_evidence"`
	Reviewer          string    `json:"reviewer"`
	CreatedAt         time.Time `json:"created_at"`
}

func normalizeCaseText(s string, max int) string {
	s = NormalizeCoverageField(s)
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func findingCaseLockTx(tx *sql.Tx, taskID int64) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('suncrow_finding_case:' || ($1::bigint)::text, 0))`, taskID)
	return err
}

func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	default:
		return 0
	}
}

func maxFindingSeverity(severities []string) string {
	best, bestRank := "", 0
	for _, s := range severities {
		if r := severityRank(s); r > bestRank {
			best, bestRank = strings.ToLower(strings.TrimSpace(s)), r
		}
	}
	return best
}

type caseFindingRow struct {
	ID                 int64
	VulnClass          string
	Name               string
	Severity           string
	Summary            string
	Status             string
	VerificationStatus string
}

func loadCaseFindingRowsTx(tx *sql.Tx, taskID int64, ids []int64) ([]caseFindingRow, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: at least one finding id is required", ErrFindingCaseInvalid)
	}
	var mode string
	if err := tx.QueryRow(`SELECT COALESCE(task_mode,'goal') FROM tasks WHERE id=$1`, taskID).Scan(&mode); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: task %d not found", ErrFindingCaseNotFound, taskID)
		}
		return nil, err
	}
	query := `
SELECT id, COALESCE(vulnclass,''), COALESCE(name,''), COALESCE(severity,''), COALESCE(summary,''),
       COALESCE(status,''), COALESCE(verification_status,'')
FROM findings WHERE id = ANY($1::bigint[]) AND task_id = $2`
	if mode == TaskModeTriage {
		// A triage task created from historical tasks reviews their findings
		// through direct source relations. Cases still belong to the triage
		// task, and original findings are never modified.
		query = `
SELECT id, COALESCE(vulnclass,''), COALESCE(name,''), COALESCE(severity,''), COALESCE(summary,''),
       COALESCE(status,''), COALESCE(verification_status,'')
FROM findings
WHERE id = ANY($1::bigint[])
  AND (task_id = $2 OR task_id IN (SELECT source_task_id FROM task_relations WHERE task_id = $2))`
	}
	rows, err := tx.Query(query, ids, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []caseFindingRow
	for rows.Next() {
		var r caseFindingRow
		if err := rows.Scan(&r.ID, &r.VulnClass, &r.Name, &r.Severity, &r.Summary, &r.Status, &r.VerificationStatus); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(ids) {
		found := map[int64]bool{}
		for _, r := range out {
			found[r.ID] = true
		}
		var missing []string
		for _, id := range ids {
			if !found[id] {
				missing = append(missing, fmt.Sprint(id))
			}
		}
		return nil, fmt.Errorf("%w: finding ids %s are not in this task or its directly related source tasks", ErrFindingNotFound, strings.Join(missing, ", "))
	}
	return out, nil
}

func distinctPositiveIDs(ids []int64) ([]int64, error) {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, fmt.Errorf("%w: finding ids must be positive", ErrFindingCaseInvalid)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

func checkCaseBlocksTx(tx *sql.Tx, taskID int64, ids []int64) error {
	if len(ids) < 2 {
		return nil
	}
	rows, err := tx.Query(`
SELECT finding_a, finding_b, COALESCE(reason,'')
FROM finding_case_blocks
WHERE task_id=$1 AND finding_a = ANY($2::bigint[]) AND finding_b = ANY($2::bigint[])`, taskID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var a, b int64
		var reason string
		if err := rows.Scan(&a, &b, &reason); err != nil {
			return err
		}
		if reason == "" {
			return fmt.Errorf("%w: findings %d and %d were manually separated; a permanent pair blocker prevents merging them again", ErrFindingCaseConflict, a, b)
		}
		return fmt.Errorf("%w: findings %d and %d were manually separated (%s); a permanent pair blocker prevents merging them again", ErrFindingCaseConflict, a, b, reason)
	}
	return rows.Err()
}

func memberCaseIDsTx(tx *sql.Tx, findingIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(findingIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(`SELECT finding_id, case_id FROM finding_case_members WHERE finding_id = ANY($1::bigint[])`, findingIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var fid, cid int64
		if err := rows.Scan(&fid, &cid); err != nil {
			return nil, err
		}
		out[fid] = cid
	}
	return out, rows.Err()
}

func insertFindingCaseEventTx(tx *sql.Tx, caseID, taskID int64, eventType, actor string, detail map[string]any) error {
	raw := []byte("{}")
	if detail != nil {
		raw, _ = json.Marshal(detail)
	}
	_, err := tx.Exec(`INSERT INTO finding_case_events(case_id, task_id, event_type, actor, detail) VALUES ($1,$2,$3,$4,$5)`,
		caseID, taskID, eventType, actor, string(raw))
	return err
}

func caseMembersTx(tx *sql.Tx, caseID int64) ([]int64, error) {
	rows, err := tx.Query(`SELECT finding_id FROM finding_case_members WHERE case_id=$1 ORDER BY finding_id`, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// insertFindingCaseMemberTx links one finding to a case. A finding belongs to at
// most one case globally, so a conflict caused by another task keeping the same
// finding is surfaced as a domain conflict instead of a raw unique violation.
func insertFindingCaseMemberTx(tx *sql.Tx, caseID, findingID int64, actor string) (bool, error) {
	res, err := tx.Exec(`INSERT INTO finding_case_members(case_id, finding_id, added_by)
VALUES ($1,$2,$3)
ON CONFLICT (finding_id) DO NOTHING`, caseID, findingID, actor)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// CreateFindingCase groups a set of same-task findings into one semantic case.
// Original findings are untouched; the case records an audit event.
func (d *DB) CreateFindingCase(taskID int64, title, summary, severity, actor string, findingIDs []int64) (*FindingCase, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("%w: task id is required", ErrFindingCaseInvalid)
	}
	ids, err := distinctPositiveIDs(findingIDs)
	if err != nil {
		return nil, err
	}
	if len(ids) < 2 {
		return nil, fmt.Errorf("%w: a finding case needs at least two distinct findings", ErrFindingCaseInvalid)
	}
	if len(ids) > FindingCaseMaxMemberBatch {
		return nil, fmt.Errorf("%w: at most %d findings may be handled in one request", ErrFindingCaseInvalid, FindingCaseMaxMemberBatch)
	}
	actor = strings.TrimSpace(actor)
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := findingCaseLockTx(tx, taskID); err != nil {
		return nil, err
	}
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM tasks WHERE id=$1)`, taskID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%w: task %d not found", ErrFindingCaseNotFound, taskID)
	}
	rows, err := loadCaseFindingRowsTx(tx, taskID, ids)
	if err != nil {
		return nil, err
	}
	if err := checkCaseBlocksTx(tx, taskID, ids); err != nil {
		return nil, err
	}
	memberCases, err := memberCaseIDsTx(tx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if cid, exists := memberCases[id]; exists {
			return nil, fmt.Errorf("%w: finding %d is already a member of case %d; merge into that case instead", ErrFindingCaseConflict, id, cid)
		}
	}
	title = normalizeCaseText(title, findingCaseMaxTitle)
	summary = normalizeCaseText(summary, findingCaseMaxText)
	if title == "" {
		first := rows[0]
		title = normalizeCaseText(strings.TrimSpace(first.Name+" "+first.VulnClass), findingCaseMaxTitle)
		if title == "" {
			title = "Finding case"
		}
	}
	if summary == "" {
		summary = normalizeCaseText(rows[0].Summary, findingCaseMaxText)
	}
	severity = strings.ToLower(strings.TrimSpace(severity))
	if severity != "" && !ValidSeverity(severity) {
		return nil, fmt.Errorf("%w: severity must be critical, high, medium or low", ErrFindingCaseInvalid)
	}
	if severity == "" {
		var sevs []string
		for _, r := range rows {
			sevs = append(sevs, r.Severity)
		}
		severity = maxFindingSeverity(sevs)
	}
	var caseID int64
	if err := tx.QueryRow(`INSERT INTO finding_cases(task_id, title, summary, severity, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		taskID, title, summary, severity, actor).Scan(&caseID); err != nil {
		return nil, err
	}
	for _, id := range ids {
		inserted, err := insertFindingCaseMemberTx(tx, caseID, id, actor)
		if err != nil {
			return nil, err
		}
		if !inserted {
			return nil, fmt.Errorf("%w: finding %d already belongs to another case", ErrFindingCaseConflict, id)
		}
	}
	if err := insertFindingCaseEventTx(tx, caseID, taskID, "created", actor, map[string]any{"finding_ids": ids, "title": title}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetFindingCase(taskID, caseID)
}

// MergeIntoFindingCase adds same-task findings to an active case. Confidential
// original findings are never modified; a blocked pair is refused permanently.
func (d *DB) MergeIntoFindingCase(taskID, caseID int64, findingIDs []int64, actor string) (*FindingCase, error) {
	if taskID <= 0 || caseID <= 0 {
		return nil, fmt.Errorf("%w: task and case ids are required", ErrFindingCaseInvalid)
	}
	candidates, err := distinctPositiveIDs(findingIDs)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: at least one finding id is required", ErrFindingCaseInvalid)
	}
	if len(candidates) > FindingCaseMaxMemberBatch {
		return nil, fmt.Errorf("%w: at most %d findings may be handled in one request", ErrFindingCaseInvalid, FindingCaseMaxMemberBatch)
	}
	actor = strings.TrimSpace(actor)
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := findingCaseLockTx(tx, taskID); err != nil {
		return nil, err
	}
	var state string
	if err := tx.QueryRow(`SELECT state FROM finding_cases WHERE id=$1 AND task_id=$2`, caseID, taskID).Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrFindingCaseNotFound
		}
		return nil, err
	}
	if state != FindingCaseActive {
		return nil, fmt.Errorf("%w: case %d is %s; create a new case instead of merging into a dissolved case", ErrFindingCaseConflict, caseID, state)
	}
	existing, err := caseMembersTx(tx, caseID)
	if err != nil {
		return nil, err
	}
	all := append(append([]int64{}, existing...), candidates...)
	all, _ = distinctPositiveIDs(all)
	if _, err := loadCaseFindingRowsTx(tx, taskID, all); err != nil {
		return nil, err
	}
	if err := checkCaseBlocksTx(tx, taskID, all); err != nil {
		return nil, err
	}
	memberCases, err := memberCaseIDsTx(tx, candidates)
	if err != nil {
		return nil, err
	}
	var added []int64
	for _, id := range candidates {
		if cid, exists := memberCases[id]; exists {
			if cid == caseID {
				continue
			}
			return nil, fmt.Errorf("%w: finding %d already belongs to case %d; one finding can belong to only one case", ErrFindingCaseConflict, id, cid)
		}
		inserted, err := insertFindingCaseMemberTx(tx, caseID, id, actor)
		if err != nil {
			return nil, err
		}
		if !inserted {
			return nil, fmt.Errorf("%w: finding %d already belongs to another case", ErrFindingCaseConflict, id)
		}
		added = append(added, id)
	}
	if len(added) > 0 {
		if _, err := tx.Exec(`UPDATE finding_cases SET updated_at=now() WHERE id=$1`, caseID); err != nil {
			return nil, err
		}
		if err := insertFindingCaseEventTx(tx, caseID, taskID, "merged", actor, map[string]any{"added_finding_ids": added}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetFindingCase(taskID, caseID)
}

// DetachFindingFromCase removes one member, writes a permanent pair blocker
// against every remaining member, and dissolves the case when fewer than two
// members remain. Dissolving releases every current membership so the remaining
// finding can join a different case; events and reviews retain the history.
func (d *DB) DetachFindingFromCase(taskID, caseID, findingID int64, reason, actor string) (*FindingCase, error) {
	if taskID <= 0 || caseID <= 0 || findingID <= 0 {
		return nil, fmt.Errorf("%w: task, case and finding ids are required", ErrFindingCaseInvalid)
	}
	reason = normalizeCaseText(reason, findingCaseMaxNote)
	if reason == "" {
		return nil, fmt.Errorf("%w: reason is required to detach a finding from a case", ErrFindingCaseInvalid)
	}
	actor = strings.TrimSpace(actor)
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := findingCaseLockTx(tx, taskID); err != nil {
		return nil, err
	}
	var state string
	if err := tx.QueryRow(`SELECT state FROM finding_cases WHERE id=$1 AND task_id=$2`, caseID, taskID).Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrFindingCaseNotFound
		}
		return nil, err
	}
	members, err := caseMembersTx(tx, caseID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(members, findingID) {
		return nil, fmt.Errorf("%w: finding %d is not a member of case %d", ErrFindingCaseConflict, findingID, caseID)
	}
	var remaining []int64
	for _, id := range members {
		if id != findingID {
			remaining = append(remaining, id)
		}
	}
	for _, other := range remaining {
		a, b := findingID, other
		if a > b {
			a, b = b, a
		}
		if _, err := tx.Exec(`INSERT INTO finding_case_blocks(task_id, finding_a, finding_b, reason, created_by)
VALUES ($1,$2,$3,$4,$5) ON CONFLICT (task_id, finding_a, finding_b) DO NOTHING`, taskID, a, b, reason, actor); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM finding_case_members WHERE case_id=$1 AND finding_id=$2`, caseID, findingID); err != nil {
		return nil, err
	}
	if err := insertFindingCaseEventTx(tx, caseID, taskID, "detached", actor, map[string]any{
		"finding_id": findingID, "reason": reason, "blocked_with": remaining,
	}); err != nil {
		return nil, err
	}
	newState := state
	if len(remaining) < 2 && state != FindingCaseDissolved {
		newState = FindingCaseDissolved
		if _, err := tx.Exec(`UPDATE finding_cases SET state=$2, updated_at=now() WHERE id=$1`, caseID, newState); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM finding_case_members WHERE case_id=$1`, caseID); err != nil {
			return nil, err
		}
		if err := insertFindingCaseEventTx(tx, caseID, taskID, "dissolved", actor, map[string]any{
			"reason": "fewer than two members remain", "released_finding_ids": remaining,
		}); err != nil {
			return nil, err
		}
	} else if _, err := tx.Exec(`UPDATE finding_cases SET updated_at=now() WHERE id=$1`, caseID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetFindingCase(taskID, caseID)
}

// UpdateFindingCaseReport writes the unified case report with optimistic
// version locking. The caller must pass the version it read.
func (d *DB) UpdateFindingCaseReport(taskID, caseID, expectedVersion int64, title, summary, severity, report, actor string) (*FindingCase, error) {
	if taskID <= 0 || caseID <= 0 {
		return nil, fmt.Errorf("%w: task and case ids are required", ErrFindingCaseInvalid)
	}
	if expectedVersion <= 0 {
		return nil, fmt.Errorf("%w: expected_version must be positive", ErrFindingCaseInvalid)
	}
	title = normalizeCaseText(title, findingCaseMaxTitle)
	summary = normalizeCaseText(summary, findingCaseMaxText)
	severity = strings.ToLower(strings.TrimSpace(severity))
	if severity != "" && !ValidSeverity(severity) {
		return nil, fmt.Errorf("%w: severity must be critical, high, medium or low", ErrFindingCaseInvalid)
	}
	if len([]rune(report)) > findingCaseMaxBody {
		return nil, fmt.Errorf("%w: report too long (max %d)", ErrFindingCaseInvalid, findingCaseMaxBody)
	}
	report = strings.TrimSpace(report)
	actor = strings.TrimSpace(actor)
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := findingCaseLockTx(tx, taskID); err != nil {
		return nil, err
	}
	var newVersion int64
	err = tx.QueryRow(`UPDATE finding_cases
SET title=$3, summary=$4, severity=$5, report=$6, report_version=report_version+1, updated_at=now()
WHERE id=$1 AND task_id=$2 AND report_version=$7
RETURNING report_version`, caseID, taskID, title, summary, severity, report, expectedVersion).Scan(&newVersion)
	if errors.Is(err, sql.ErrNoRows) {
		var cur int64
		if qerr := tx.QueryRow(`SELECT report_version FROM finding_cases WHERE id=$1 AND task_id=$2`, caseID, taskID).Scan(&cur); qerr != nil {
			if errors.Is(qerr, sql.ErrNoRows) {
				return nil, ErrFindingCaseNotFound
			}
			return nil, qerr
		}
		return nil, fmt.Errorf("%w: expected version %d, current version is %d", ErrFindingCaseVersionConflict, expectedVersion, cur)
	}
	if err != nil {
		return nil, err
	}
	if err := insertFindingCaseEventTx(tx, caseID, taskID, "report_updated", actor, map[string]any{
		"expected_version": expectedVersion, "new_version": newVersion,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetFindingCase(taskID, caseID)
}

// RecordFindingCaseReview stores a per-finding semantic review. A "merged"
// verdict without a reason and root-cause evidence is downgraded to
// "independent": similarity alone can never merge findings.
func (d *DB) RecordFindingCaseReview(taskID, caseID, findingID int64, decision, reason, rootCauseEvidence, reviewer string) (*FindingCaseReview, error) {
	if taskID <= 0 || caseID <= 0 || findingID <= 0 {
		return nil, fmt.Errorf("%w: task, case and finding ids are required", ErrFindingCaseInvalid)
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	if decision == "" {
		decision = FindingCaseDecisionIndependent
	}
	if decision != FindingCaseDecisionMerged && decision != FindingCaseDecisionIndependent {
		return nil, fmt.Errorf("%w: decision must be merged or independent", ErrFindingCaseInvalid)
	}
	reason = normalizeCaseText(reason, findingCaseMaxNote)
	rootCauseEvidence = normalizeCaseText(rootCauseEvidence, findingCaseMaxText)
	reviewer = strings.TrimSpace(reviewer)
	downgraded := false
	if decision == FindingCaseDecisionMerged && (reason == "" || rootCauseEvidence == "") {
		decision = FindingCaseDecisionIndependent
		downgraded = true
		if reason == "" {
			reason = "insufficient evidence: reason and root_cause_evidence are required to merge"
		}
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := findingCaseLockTx(tx, taskID); err != nil {
		return nil, err
	}
	var member bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM finding_case_members WHERE case_id=$1 AND finding_id=$2)`, caseID, findingID).Scan(&member); err != nil {
		return nil, err
	}
	if !member {
		// Distinguish a missing case from a non-member finding.
		var exists bool
		_ = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM finding_cases WHERE id=$1 AND task_id=$2)`, caseID, taskID).Scan(&exists)
		if !exists {
			return nil, ErrFindingCaseNotFound
		}
		return nil, fmt.Errorf("%w: finding %d is not a member of case %d", ErrFindingCaseConflict, findingID, caseID)
	}
	var review FindingCaseReview
	err = tx.QueryRow(`INSERT INTO finding_case_reviews(case_id, task_id, finding_id, decision, reason, root_cause_evidence, reviewer)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
		caseID, taskID, findingID, decision, reason, rootCauseEvidence, reviewer).Scan(&review.ID, &review.CreatedAt)
	if err != nil {
		return nil, err
	}
	review.CaseID, review.FindingID = caseID, findingID
	review.Decision, review.Reason, review.RootCauseEvidence, review.Reviewer = decision, reason, rootCauseEvidence, reviewer
	if err := insertFindingCaseEventTx(tx, caseID, taskID, "review_recorded", reviewer, map[string]any{
		"finding_id": findingID, "decision": decision, "downgraded_from_merged": downgraded,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &review, nil
}

// GetFindingCase loads one case with members, recent events and reviews.
func (d *DB) GetFindingCase(taskID, caseID int64) (*FindingCase, error) {
	c := &FindingCase{}
	err := d.QueryRow(`SELECT id, task_id, title, summary, severity, report, report_version, state, created_by, created_at, updated_at
FROM finding_cases WHERE id=$1 AND task_id=$2`, caseID, taskID).
		Scan(&c.ID, &c.TaskID, &c.Title, &c.Summary, &c.Severity, &c.Report, &c.ReportVersion, &c.State, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFindingCaseNotFound
	}
	if err != nil {
		return nil, err
	}
	members, err := d.Query(`SELECT m.finding_id, COALESCE(f.vulnclass,''), COALESCE(f.name,''), COALESCE(f.severity,''),
       COALESCE(f.summary,''), COALESCE(f.status,''), COALESCE(f.verification_status,''), m.added_by, m.added_at
FROM finding_case_members m JOIN findings f ON f.id = m.finding_id
WHERE m.case_id=$1 ORDER BY m.finding_id`, caseID)
	if err != nil {
		return nil, err
	}
	defer members.Close()
	for members.Next() {
		var m FindingCaseMember
		if err := members.Scan(&m.FindingID, &m.VulnClass, &m.Name, &m.Severity, &m.Summary, &m.Status, &m.VerificationStatus, &m.AddedBy, &m.AddedAt); err != nil {
			return nil, err
		}
		c.Members = append(c.Members, m)
	}
	if err := members.Err(); err != nil {
		return nil, err
	}
	events, err := d.Query(`SELECT id, case_id, event_type, actor, detail, created_at
FROM finding_case_events WHERE case_id=$1 ORDER BY id DESC LIMIT 50`, caseID)
	if err != nil {
		return nil, err
	}
	defer events.Close()
	for events.Next() {
		var ev FindingCaseEvent
		var raw []byte
		if err := events.Scan(&ev.ID, &ev.CaseID, &ev.EventType, &ev.Actor, &raw, &ev.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &ev.Detail)
		c.Events = append(c.Events, ev)
	}
	if err := events.Err(); err != nil {
		return nil, err
	}
	reviews, err := d.Query(`SELECT id, case_id, finding_id, decision, reason, root_cause_evidence, reviewer, created_at
FROM finding_case_reviews WHERE case_id=$1 ORDER BY id DESC LIMIT 50`, caseID)
	if err != nil {
		return nil, err
	}
	defer reviews.Close()
	for reviews.Next() {
		var r FindingCaseReview
		if err := reviews.Scan(&r.ID, &r.CaseID, &r.FindingID, &r.Decision, &r.Reason, &r.RootCauseEvidence, &r.Reviewer, &r.CreatedAt); err != nil {
			return nil, err
		}
		c.Reviews = append(c.Reviews, r)
	}
	return c, reviews.Err()
}

// ListFindingCases lists a task's cases newest first, bounded to limit.
func (d *DB) ListFindingCases(taskID int64, limit int) ([]*FindingCase, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("%w: task id is required", ErrFindingCaseInvalid)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := d.Query(`SELECT id FROM finding_cases WHERE task_id=$1 ORDER BY id DESC LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]*FindingCase, 0, len(ids))
	for _, id := range ids {
		c, err := d.GetFindingCase(taskID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// FindingCaseIDForFinding returns the case a finding currently belongs to (0 if none).
func (d *DB) FindingCaseIDForFinding(findingID int64) (int64, error) {
	if findingID <= 0 {
		return 0, nil
	}
	var caseID int64
	err := d.QueryRow(`SELECT case_id FROM finding_case_members WHERE finding_id=$1`, findingID).Scan(&caseID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return caseID, err
}

// FindingCaseIDsByFindingIDs returns a map of standalone finding id → case id
// for every finding currently attached to a case. Missing findings are simply
// absent from the map; invalid ids are ignored so callers can pass DTO batches.
func (d *DB) FindingCaseIDsByFindingIDs(findingIDs []int64) (map[int64]int64, error) {
	out := make(map[int64]int64)
	seen := make(map[int64]bool, len(findingIDs))
	ids := make([]int64, 0, len(findingIDs))
	for _, id := range findingIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.Query(`SELECT finding_id, case_id FROM finding_case_members WHERE finding_id = ANY($1::bigint[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var findingID, caseID int64
		if err := rows.Scan(&findingID, &caseID); err != nil {
			return nil, err
		}
		out[findingID] = caseID
	}
	return out, rows.Err()
}

// FindingCaseTaskID resolves the owning task of a case id. It returns
// ErrFindingCaseNotFound when the case does not exist.
func (d *DB) FindingCaseTaskID(caseID int64) (int64, error) {
	if caseID <= 0 {
		return 0, ErrFindingCaseNotFound
	}
	var taskID int64
	err := d.QueryRow(`SELECT task_id FROM finding_cases WHERE id=$1`, caseID).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrFindingCaseNotFound
	}
	return taskID, err
}
