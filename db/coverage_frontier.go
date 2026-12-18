package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	TaskModeGoal     = "goal"
	TaskModeCoverage = "coverage"
	TaskModeTriage   = "triage"

	FrontierUntested      = "untested"
	FrontierRunning       = "running"
	FrontierVerifiedClean = "verified_clean"
	FrontierVulnerable    = "vulnerable"
	FrontierWaived        = "waived"
	FrontierOutOfScope    = "out_of_scope"

	MaxFrontierRiskAreas = 32
	MaxFrontierCells     = 2000
	maxFrontierReason    = 500
)

// ValidTaskMode reports whether mode is one of the supported task modes.
func ValidTaskMode(mode string) bool {
	return mode == TaskModeGoal || mode == TaskModeCoverage || mode == TaskModeTriage
}

// NormalizeRiskArea folds a risk class to one canonical key so "SQL injection",
// "SQLi" and "sqli" do not become three distinct frontier cells.
func NormalizeRiskArea(raw string) string {
	s := strings.ToLower(NormalizeCoverageField(raw))
	if s == "" {
		return ""
	}
	if alias, ok := riskAreaAliases[s]; ok {
		return alias
	}
	return s
}

var riskAreaAliases = map[string]string{
	"sql injection":                     "sqli",
	"sql_injection":                     "sqli",
	"sql-injection":                     "sqli",
	"bola":                              "idor",
	"broken object level authorization": "idor",
	"broken object":                     "idor",
	"broken object level authorisation": "idor",
	"cross-site scripting":              "xss",
	"cross site scripting":              "xss",
	"rce":                               "rce",
	"command injection":                 "rce",
	"command_injection":                 "rce",
	"cmdi":                              "rce",
	"remote code execution":             "rce",
	"lfi":                               "lfi",
	"path traversal":                    "lfi",
	"path_traversal":                    "lfi",
	"directory traversal":               "lfi",
	"local file inclusion":              "lfi",
	"broken access control":             "access_control",
	"access control":                    "access_control",
	"broken authentication":             "auth",
	"authentication":                    "auth",
	"arbitrary file upload":             "upload",
	"unrestricted file upload":          "upload",
	"server-side request forgery":       "ssrf",
	"server side request forgery":       "ssrf",
	"open redirect":                     "open_redirect",
}

// CoverageCell is one frontier cell: a surface x risk class x actor state.
type CoverageCell struct {
	ID        int64     `json:"-"`
	Surface   string    `json:"surface"`
	RiskArea  string    `json:"risk_area"`
	Actor     string    `json:"actor"`
	State     string    `json:"state"`
	Reason    string    `json:"reason,omitempty"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CoverageFrontier is the bounded view of one task's coverage state.
type CoverageFrontier struct {
	TaskID    int64          `json:"task_id"`
	Mode      string         `json:"task_mode"`
	Total     int            `json:"total"`
	Uncovered int            `json:"uncovered"`
	ByState   map[string]int `json:"by_state"`
	Cells     []CoverageCell `json:"cells"`
}

// TaskMode returns tasks.task_mode (goal by default).
func (s *AssetStore) DB() *DB {
	if s == nil {
		return nil
	}
	return s.db
}

// TaskMode returns tasks.task_mode (goal by default).
func (s *AssetStore) TaskMode(taskID int64) (string, error) {
	if taskID <= 0 {
		return TaskModeGoal, nil
	}
	var mode string
	if err := s.db.QueryRow(`SELECT COALESCE(task_mode,'goal') FROM tasks WHERE id=$1`, taskID).Scan(&mode); err != nil {
		return TaskModeGoal, err
	}
	if !ValidTaskMode(mode) {
		return TaskModeGoal, nil
	}
	return mode, nil
}

// SetTaskMode validates and updates tasks.task_mode.
func (s *AssetStore) SetTaskMode(taskID int64, mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = TaskModeGoal
	}
	if !ValidTaskMode(mode) {
		return fmt.Errorf("task_mode must be goal, coverage or triage")
	}
	res, err := s.db.Exec(`UPDATE tasks SET task_mode=$2 WHERE id=$1`, taskID, mode)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func normalizeFrontierSurface(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if cut := strings.IndexAny(s, "/?# \t\r\n"); cut >= 0 {
		s = s[:cut]
	}
	if at := strings.LastIndexByte(s, '@'); at >= 0 {
		s = s[at+1:]
	}
	s = strings.TrimPrefix(s, "*.")
	s = strings.Trim(s, "[]")
	s = strings.TrimRight(s, ".")
	if s == "" || strings.ContainsAny(s, ",;'\"\\") {
		return ""
	}
	return s
}

func coverageSurfaceHost(surface string) string {
	s := strings.TrimSpace(surface)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return normalizeFrontierSurface(u.Hostname())
		}
	}
	if !strings.ContainsAny(s, " /") {
		// A bare host/IP/CIDR is its own surface.
		return normalizeFrontierSurface(s)
	}
	if m := frontierHostRe.FindString(s); m != "" {
		return normalizeFrontierSurface(m)
	}
	if m := frontierIPRe.FindString(s); m != "" {
		return normalizeFrontierSurface(m)
	}
	return ""
}

var (
	frontierHostRe = regexp.MustCompile(`(?i)\b[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+\b`)
	frontierIPRe   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

func frontierRiskAreasTx(tx *sql.Tx, taskID int64) ([]string, error) {
	rows, err := tx.Query(`
SELECT n.payload FROM exploration_nodes n
JOIN tasks t ON t.exploration_id = n.exploration_id
WHERE t.id = $1 AND n.kind = 'goal'`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var p struct {
			VulnClass string `json:"vulnclass"`
		}
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		if ra := NormalizeRiskArea(p.VulnClass); ra != "" {
			seen[ra] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for ra := range seen {
		out = append(out, ra)
	}
	sort.Strings(out)
	if len(out) > MaxFrontierRiskAreas {
		out = out[:MaxFrontierRiskAreas]
	}
	return out, nil
}

func frontierSurfacesTx(tx *sql.Tx, taskID int64) ([]string, error) {
	rows, err := tx.Query(`
SELECT COALESCE(domain,''), COALESCE(net::text,'')
FROM task_scope
WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false
  AND kind IN ('root_domain','subdomain','domain','ip','cidr')
UNION ALL
SELECT value, '' FROM task_scope_egress WHERE task_id=$1`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var dom, netStr string
		if err := rows.Scan(&dom, &netStr); err != nil {
			return nil, err
		}
		for _, raw := range []string{dom, netStr} {
			if s := normalizeFrontierSurface(raw); s != "" {
				seen[s] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

func ensureCoverageFrontierTx(tx *sql.Tx, taskID int64) (int, error) {
	var mode string
	if err := tx.QueryRow(`SELECT COALESCE(task_mode,'goal') FROM tasks WHERE id=$1`, taskID).Scan(&mode); err != nil {
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	if mode != TaskModeCoverage {
		return 0, nil
	}
	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM coverage_frontier WHERE task_id=$1`, taskID).Scan(&existing); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('suncrow_coverage_frontier:' || ($1::bigint)::text, 0))`, taskID); err != nil {
		return 0, err
	}
	// Re-check under the advisory lock: another writer may have seeded.
	if err := tx.QueryRow(`SELECT COUNT(*) FROM coverage_frontier WHERE task_id=$1`, taskID).Scan(&existing); err != nil {
		return 0, err
	}
	if existing >= MaxFrontierCells {
		return 0, nil
	}
	risks, err := frontierRiskAreasTx(tx, taskID)
	if err != nil {
		return 0, err
	}
	if len(risks) == 0 {
		return 0, nil
	}
	surfaces, err := frontierSurfacesTx(tx, taskID)
	if err != nil {
		return 0, err
	}
	if len(surfaces) == 0 {
		return 0, nil
	}
	inserted := 0
	for _, surface := range surfaces {
		for _, risk := range risks {
			if existing+inserted >= MaxFrontierCells {
				return inserted, nil
			}
			res, err := tx.Exec(`INSERT INTO coverage_frontier(task_id, surface, risk_area, actor, state, updated_by)
VALUES ($1,$2,$3,'*','untested','scope_seed') ON CONFLICT (task_id, surface, risk_area, actor) DO NOTHING`, taskID, surface, risk)
			if err != nil {
				return inserted, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				inserted++
			}
		}
	}
	return inserted, nil
}

// SeedCoverageFrontier materializes frontier cells for a coverage-mode task
// from operator-approved scope only. It is idempotent and a no-op for goal mode.
func (s *AssetStore) SeedCoverageFrontier(taskID int64) (int, error) {
	if taskID <= 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	n, err := ensureCoverageFrontierTx(tx, taskID)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func frontierStateForOutcome(outcome string) string {
	switch outcome {
	case OutcomeReported:
		return FrontierVulnerable
	case OutcomeNoIssueFound, OutcomeRuledOut:
		return FrontierVerifiedClean
	case OutcomeNotApplicable:
		return FrontierOutOfScope
	case OutcomeNeedsFollowUp:
		return FrontierUntested
	default:
		return ""
	}
}

// syncCoverageFrontierTx mirrors one record_coverage write onto any matching
// seeded frontier cell, in the same transaction as the ledger write.
func syncCoverageFrontierTx(tx *sql.Tx, taskID int64, e CoverageEntry) error {
	if _, err := ensureCoverageFrontierTx(tx, taskID); err != nil {
		return err
	}
	newState := frontierStateForOutcome(e.Outcome)
	if newState == "" {
		return nil
	}
	host := coverageSurfaceHost(e.Surface)
	rows, err := tx.Query(`
SELECT id, surface, actor, state FROM coverage_frontier
WHERE task_id=$1 AND risk_area=$2 AND (surface=$3 OR ($4 <> '' AND surface=$4))`, taskID, NormalizeRiskArea(e.RiskArea), e.Surface, host)
	if err != nil {
		return err
	}
	type match struct {
		id     int64
		surf   string
		actor  string
		oldEst string
	}
	var matches []match
	for rows.Next() {
		var m match
		if err := rows.Scan(&m.id, &m.surf, &m.actor, &m.oldEst); err != nil {
			rows.Close()
			return err
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, m := range matches {
		if m.oldEst == FrontierWaived || m.oldEst == newState {
			continue
		}
		if _, err := tx.Exec(`UPDATE coverage_frontier SET state=$2, reason=$3, updated_by=$4, updated_at=now() WHERE id=$1`,
			m.id, newState, e.Reason, e.Worker); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO coverage_frontier_history(task_id, cell_id, surface, risk_area, actor, old_state, new_state, reason, changed_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, taskID, m.id, m.surf, NormalizeRiskArea(e.RiskArea), m.actor, m.oldEst, newState, e.Reason, e.Worker); err != nil {
			return err
		}
	}
	return nil
}

// CoverageFrontierState returns the bounded frontier view for a task, seeding
// eligible cells on first read.
func (s *AssetStore) CoverageFrontierState(taskID int64, limit int) (*CoverageFrontier, error) {
	if _, err := s.SeedCoverageFrontier(taskID); err != nil {
		return nil, err
	}
	mode, err := s.TaskMode(taskID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	out := &CoverageFrontier{TaskID: taskID, Mode: mode, ByState: map[string]int{}}
	rows, err := s.db.Query(`SELECT state, COUNT(*) FROM coverage_frontier WHERE task_id=$1 GROUP BY state`, taskID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.ByState[state] = n
		out.Total += n
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out.Uncovered = out.ByState[FrontierUntested] + out.ByState[FrontierRunning]
	cellRows, err := s.db.Query(`
SELECT surface, risk_area, actor, state, reason, updated_by, updated_at
FROM coverage_frontier WHERE task_id=$1
ORDER BY CASE state WHEN 'untested' THEN 0 WHEN 'running' THEN 1 WHEN 'vulnerable' THEN 2 ELSE 3 END,
         risk_area, surface, actor
LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer cellRows.Close()
	for cellRows.Next() {
		var c CoverageCell
		if err := cellRows.Scan(&c.Surface, &c.RiskArea, &c.Actor, &c.State, &c.Reason, &c.UpdatedBy, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out.Cells = append(out.Cells, c)
	}
	return out, cellRows.Err()
}

// CoverageGate reports whether coverage-mode completion is blocked by untested
// or running cells, with a bounded sample so the refusal is actionable.
func (s *AssetStore) CoverageGate(taskID int64) (uncovered int, sample []CoverageCell, blocked bool, err error) {
	if taskID <= 0 {
		return 0, nil, false, nil
	}
	mode, err := s.TaskMode(taskID)
	if err != nil || mode != TaskModeCoverage {
		return 0, nil, false, err
	}
	if _, err := s.SeedCoverageFrontier(taskID); err != nil {
		return 0, nil, false, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM coverage_frontier WHERE task_id=$1 AND state IN ('untested','running')`, taskID).Scan(&uncovered); err != nil {
		return 0, nil, false, err
	}
	if uncovered == 0 {
		return 0, nil, false, nil
	}
	rows, err := s.db.Query(`
SELECT surface, risk_area, actor, state, reason, updated_by, updated_at
FROM coverage_frontier WHERE task_id=$1 AND state IN ('untested','running')
ORDER BY risk_area, surface, actor LIMIT 8`, taskID)
	if err != nil {
		return uncovered, nil, true, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CoverageCell
		if err := rows.Scan(&c.Surface, &c.RiskArea, &c.Actor, &c.State, &c.Reason, &c.UpdatedBy, &c.UpdatedAt); err != nil {
			return uncovered, nil, true, err
		}
		sample = append(sample, c)
	}
	return uncovered, sample, true, rows.Err()
}

// WaiveCoverageCell is the operator waiver path: it requires a reason, moves
// matching cell(s) to waived, and appends a frontier history row. It never
// modifies the original finding or ledger evidence.
func (s *AssetStore) WaiveCoverageCell(taskID int64, surface, riskArea, actor, reason, by string) (int, error) {
	if taskID <= 0 {
		return 0, fmt.Errorf("task id is required")
	}
	riskArea = NormalizeRiskArea(riskArea)
	if riskArea == "" {
		return 0, fmt.Errorf("risk_area is required")
	}
	surface = strings.TrimSpace(surface)
	if surface != "" {
		surface = normalizeFrontierSurface(surface)
		if surface == "" {
			return 0, fmt.Errorf("surface is not a valid host or scope value")
		}
	}
	if actor = strings.TrimSpace(actor); actor == "" {
		actor = "*"
	}
	reason = NormalizeCoverageField(reason)
	if reason == "" {
		return 0, fmt.Errorf("reason is required for a coverage waiver")
	}
	if len([]rune(reason)) > maxFrontierReason {
		return 0, fmt.Errorf("reason too long (max %d)", maxFrontierReason)
	}
	if by = strings.TrimSpace(by); by == "" {
		by = "operator"
	}
	if _, err := s.SeedCoverageFrontier(taskID); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('suncrow_coverage_frontier:' || ($1::bigint)::text, 0))`, taskID); err != nil {
		return 0, err
	}
	query := `SELECT id, surface, actor, state FROM coverage_frontier WHERE task_id=$1 AND risk_area=$2 AND actor=$3`
	args := []any{taskID, riskArea, actor}
	if surface != "" {
		query += ` AND surface=$4`
		args = append(args, surface)
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return 0, err
	}
	var cells []struct {
		id      int64
		state   string
		surface string
		actor   string
	}
	for rows.Next() {
		var c struct {
			id      int64
			state   string
			surface string
			actor   string
		}
		if err := rows.Scan(&c.id, &c.surface, &c.actor, &c.state); err != nil {
			rows.Close()
			return 0, err
		}
		cells = append(cells, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(cells) == 0 {
		return 0, fmt.Errorf("no matching coverage frontier cell (risk_area=%s actor=%s surface=%s)", riskArea, actor, surface)
	}
	changed := 0
	for _, c := range cells {
		if c.state == FrontierWaived {
			continue
		}
		if _, err := tx.Exec(`UPDATE coverage_frontier SET state=$2, reason=$3, updated_by=$4, updated_at=now() WHERE id=$1`,
			c.id, FrontierWaived, reason, by); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO coverage_frontier_history(task_id, cell_id, surface, risk_area, actor, old_state, new_state, reason, changed_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, taskID, c.id, c.surface, riskArea, c.actor, c.state, FrontierWaived, reason, by); err != nil {
			return 0, err
		}
		changed++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changed, nil
}
