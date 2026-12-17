package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// DBFinding is a row in the standalone findings table. It persists across task
// deletion unless the caller explicitly requests related finding cleanup.
type DBFinding struct {
	TrafficCount          int
	EvidenceVersion       int64
	ReportEvidenceVersion int64
	TrafficBindings       []FindingTrafficBinding // populated only for export

	ID                 int64
	TaskID             *int64
	NodeID             *int64
	VulnClass          string
	Name               string // vulnerability name (readable title); when empty the frontend falls back to VulnClass
	Severity           string
	Summary            string
	Evidence           string
	Worker             string
	AssetIDs           []int64
	AssetRefs          []AssetRefSummary
	Status             string
	ReportState        string // none / submitted / accepted / rejected / duplicate; separate from Status
	PoELevel           int    // proof-of-exploitation level 0-4 (S1); 0 = none declared
	VerificationStatus string // verified / unverified / blocked / not_assessed / false_positive
	VerificationNote   string // why the status was reached; empty when verified
	Report             string // detailed report (Markdown); only populated by GetFinding, not by list queries
	ReportZH           string // Chinese translation of Report, generated on demand; only populated by GetFinding
	Fingerprint        string
	DuplicateOf        *int64 // canonical finding id when this row is a later discovery
	CreatedAt          time.Time
	TaskDescription    string // populated via LEFT JOIN on tasks

	Counterevidence     string // what was tested and did not work; optional, "" = not given
	ConfidenceRationale string // why the conclusion holds; optional, "" = not given
}

// Finding triage states (findings.status).
const (
	FindingPending       = "pending"        // Pending
	FindingInProgress    = "in_progress"    // In progress
	FindingConfirmed     = "confirmed"      // Confirmed (a real vulnerability, not yet fixed)
	FindingResolved      = "resolved"       // Resolved
	FindingFixed         = "fixed"          // Fixed
	FindingFalsePositive = "false_positive" // False positive
	FindingIgnored       = "ignored"        // Ignored
	FindingDuplicate     = "duplicate"      // Duplicate
	FindingRiskAccepted  = "risk_accepted"  // Risk accepted
)

// ValidFindingStatus reports whether s is a known triage state.
func ValidFindingStatus(s string) bool {
	switch s {
	case FindingPending, FindingInProgress, FindingConfirmed, FindingResolved, FindingFixed,
		FindingFalsePositive, FindingIgnored, FindingDuplicate, FindingRiskAccepted:
		return true
	}
	return false
}

// Finding report stages (findings.report_state). A workflow stage after triage,
// not a verdict: a finding can be confirmed and submitted at the same time.
// RSI lesson extraction still reads findings.status.
const (
	FindingReportNone      = "none"
	FindingReportSubmitted = "submitted"
	FindingReportAccepted  = "accepted"
	FindingReportRejected  = "rejected"
	FindingReportDuplicate = "duplicate"
)

// ValidFindingReportState reports whether s is a known report stage.
func ValidFindingReportState(s string) bool {
	switch s {
	case FindingReportNone, FindingReportSubmitted, FindingReportAccepted,
		FindingReportRejected, FindingReportDuplicate:
		return true
	}
	return false
}

// Finding severity levels (findings.severity).
const (
	SeverityCritical = "critical" // Critical
	SeverityHigh     = "high"     // High
	SeverityMedium   = "medium"   // Medium
	SeverityLow      = "low"      // Low
)

// ValidSeverity reports whether s is a known severity level.
func ValidSeverity(s string) bool {
	switch s {
	case SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow:
		return true
	}
	return false
}

// AddFinding inserts a finding into the standalone findings table. taskID and
// nodeID may be 0 (stored as NULL). name may be "" (frontend falls back to
// vulnclass). Returns the new finding id.
func (d *DB) AddFinding(taskID, nodeID int64, vulnclass, name, severity, summary, evidence, worker string, assetIDs []int64) (int64, error) {
	aidsJSON, _ := json.Marshal(assetIDs)
	if assetIDs == nil {
		aidsJSON = []byte("[]")
	}
	var tid, nid *int64
	if taskID > 0 {
		tid = &taskID
	}
	if nodeID > 0 {
		nid = &nodeID
	}
	id, _, err := insertFindingRow(d, findingInsert{
		taskID: tid, nodeID: nid, vulnclass: vulnclass, name: name, severity: severity,
		summary: summary, evidence: evidence, worker: worker, assetIDsJSON: string(aidsJSON),
	})
	return id, err
}

// findingQuerier is implemented by *DB and *sql.Tx; both insert paths share it
// so agent findings and standalone findings get identical dedup semantics.
type findingQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

type findingInsert struct {
	taskID, nodeID                               *int64
	vulnclass, name, severity, summary, evidence string
	worker, assetIDsJSON                         string
	counterevidence, confidenceRationale         string
	assetRefIDs                                  []int64
	assetRefSource                               string
	duplicateOf                                  int64
	forceRegister                                bool
}

// FindingFingerprint is the single identity function used by agent-side
// duplicate suggestions, the transactional writer, and historical repair.
// Returning an empty string means the evidence is not anchored well enough for
// automatic deduplication; the finding is still recorded as an independent row.
func FindingFingerprint(in RecordFindingInput) string {
	return findingFingerprint(in.VulnClass, in.Name, in.Severity, in.Summary, in.Evidence,
		in.AssetIDs, in.TaskID, in.AssetRefIDs...)
}

// insertFindingRow records one finding. The first observation of an identity
// becomes the canonical row (dedup_key set); later observations keep their own
// task/node history, get dedup_key = ” and point at it through duplicate_of.
// The returned id is always the row just inserted; duplicateOf is the canonical
// id when this was a duplicate.
func insertFindingRow(q findingQuerier, in findingInsert) (id int64, duplicateOf int64, err error) {
	var taskID, nodeID int64
	if in.taskID != nil {
		taskID = *in.taskID
	}
	if in.nodeID != nil {
		nodeID = *in.nodeID
	}
	var assetIDs []int64
	_ = json.Unmarshal([]byte(in.assetIDsJSON), &assetIDs)
	if assetIDs == nil {
		assetIDs = []int64{}
	}
	rawAssets, _ := json.Marshal(assetIDs)
	in.assetIDsJSON = string(rawAssets)
	identityInput := RecordFindingInput{
		TaskID: taskID, VulnClass: in.vulnclass, Name: in.name, Severity: in.severity,
		Summary: in.summary, Evidence: in.evidence, AssetIDs: assetIDs, AssetRefIDs: in.assetRefIDs,
	}
	fingerprint := FindingFingerprint(identityInput)
	key := fingerprint
	if in.forceRegister {
		key = ""
	}
	if in.duplicateOf > 0 && !in.forceRegister {
		canonicalID, status, err := findingCanonicalTarget(q, in.duplicateOf)
		if err != nil {
			return 0, 0, err
		}
		if canonicalID > 0 && !dismissesFindingDedup(status) {
			return insertFindingDuplicateRow(q, in, taskID, nodeID, fingerprint, canonicalID)
		}
		// A triage/fingerprint suggestion can go stale between lookup and commit.
		// Preserve the observation and let the database identity decide instead.
		in.duplicateOf = 0
	}
	if key == "" {
		err = q.QueryRow(`
INSERT INTO findings(task_id, node_id, vulnclass, name, severity, summary, evidence, worker,
                     asset_ids, counterevidence, confidence_rationale, fingerprint, dedup_key, dedup_bypass)
VALUES(NULLIF($1,0), NULLIF($2,0), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, '', $13)
RETURNING id`,
			taskID, nodeID, in.vulnclass, in.name, in.severity, in.summary, in.evidence, in.worker,
			in.assetIDsJSON, in.counterevidence, in.confidenceRationale, fingerprint, in.forceRegister).Scan(&id)
		if err != nil {
			return 0, 0, err
		}
		if err := insertFindingAssetRefs(q, id, in.assetRefIDs, in.assetRefSource); err != nil {
			return 0, 0, err
		}
		return id, 0, nil
	}
	if _, err := q.Exec(`SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key); err != nil {
		return 0, 0, err
	}
	// ON CONFLICT on the partial unique index makes this race-safe even inside
	// a caller's transaction: a concurrent canonical insert returns no row
	// instead of aborting the transaction with a unique violation.
	for attempt := 0; attempt < 3; attempt++ {
		err = q.QueryRow(`
INSERT INTO findings(task_id, node_id, vulnclass, name, severity, summary, evidence, worker,
                     asset_ids, counterevidence, confidence_rationale, fingerprint, dedup_key, dedup_bypass)
VALUES(NULLIF($1,0), NULLIF($2,0), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, false)
ON CONFLICT (dedup_key) WHERE dedup_key <> '' DO NOTHING
RETURNING id`,
			taskID, nodeID, in.vulnclass, in.name, in.severity, in.summary, in.evidence, in.worker,
			in.assetIDsJSON, in.counterevidence, in.confidenceRationale, fingerprint, key).Scan(&id)
		if err == nil {
			if err := insertFindingAssetRefs(q, id, in.assetRefIDs, in.assetRefSource); err != nil {
				return 0, 0, err
			}
			return id, 0, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, 0, err
		}
		var canonicalStatus string
		err := q.QueryRow(`SELECT id, COALESCE(status,'pending') FROM findings WHERE dedup_key=$1 FOR UPDATE`, key).Scan(&duplicateOf, &canonicalStatus)
		if errors.Is(err, sql.ErrNoRows) {
			// The conflicting row may have been deleted between the insert and
			// lookup. Retry the reservation against the now-current table state.
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		if dismissesFindingDedup(canonicalStatus) {
			if err := releaseFindingDedupKey(q, duplicateOf, key); err != nil {
				return 0, 0, err
			}
			continue
		}
		return insertFindingDuplicateRow(q, in, taskID, nodeID, fingerprint, duplicateOf)
	}
	return 0, 0, fmt.Errorf("could not reserve finding identity after concurrent changes")
}

func dismissesFindingDedup(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case FindingFalsePositive, FindingIgnored, FindingDuplicate:
		return true
	default:
		return false
	}
}

func insertFindingDuplicateRow(q findingQuerier, in findingInsert, taskID, nodeID int64, fingerprint string, duplicateOf int64) (int64, int64, error) {
	var id int64
	err := q.QueryRow(`
INSERT INTO findings(task_id, node_id, vulnclass, name, severity, summary, evidence, worker,
                     asset_ids, counterevidence, confidence_rationale, fingerprint, dedup_key, duplicate_of, dedup_bypass)
VALUES(NULLIF($1,0), NULLIF($2,0), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, '', $13, false)
RETURNING id`,
		taskID, nodeID, in.vulnclass, in.name, in.severity, in.summary, in.evidence, in.worker,
		in.assetIDsJSON, in.counterevidence, in.confidenceRationale, fingerprint, duplicateOf).Scan(&id)
	if err != nil {
		return 0, 0, err
	}
	if err := insertFindingAssetRefs(q, id, in.assetRefIDs, in.assetRefSource); err != nil {
		return 0, 0, err
	}
	return id, duplicateOf, nil
}

func findingCanonicalTarget(q findingQuerier, findingID int64) (int64, string, error) {
	var id int64
	var status string
	err := q.QueryRow(`
WITH RECURSIVE chain(id, duplicate_of, status, depth) AS (
    SELECT id, duplicate_of, COALESCE(status,'pending'), 0 FROM findings WHERE id=$1
    UNION ALL
    SELECT f.id, f.duplicate_of, COALESCE(f.status,'pending'), c.depth+1
    FROM findings f JOIN chain c ON f.id=c.duplicate_of WHERE c.depth < 32
)
SELECT id, status FROM chain WHERE duplicate_of IS NULL ORDER BY depth DESC LIMIT 1`, findingID).Scan(&id, &status)
	if err == sql.ErrNoRows {
		return 0, "", nil
	}
	return id, status, err
}

// releaseFindingDedupKey frees a dismissed canonical identity and promotes an
// active observation, if one exists, so future reports cannot be hidden under a
// false-positive/ignored/duplicate row.
func releaseFindingDedupKey(q findingQuerier, canonicalID int64, key string) error {
	if _, err := q.Exec(`UPDATE findings SET dedup_key='' WHERE id=$1 AND dedup_key=$2`, canonicalID, key); err != nil {
		return err
	}
	var promoted int64
	err := q.QueryRow(`SELECT id FROM findings WHERE duplicate_of=$1 AND status NOT IN ('false_positive','ignored','duplicate') ORDER BY created_at, id LIMIT 1 FOR UPDATE`, canonicalID).Scan(&promoted)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE findings SET duplicate_of=NULL, dedup_key=$1 WHERE id=$2`, key, promoted); err != nil {
		return err
	}
	return reparentFindingDescendants(q, canonicalID, promoted)
}

func reparentFindingDescendants(q findingQuerier, oldRootID, newRootID int64) error {
	_, err := q.Exec(`WITH RECURSIVE descendants(id) AS (
    SELECT id FROM findings WHERE duplicate_of=$1
    UNION
    SELECT f.id FROM findings f JOIN descendants d ON f.duplicate_of=d.id
)
UPDATE findings SET duplicate_of=$2
WHERE id IN (SELECT id FROM descendants) AND id<>$2`, oldRootID, newRootID)
	return err
}

// restoreFindingDedupKey puts a reactivated canonical finding back into the
// identity pool. If another active canonical was registered while this row was
// dismissed, this observation is linked to that canonical instead.
func restoreFindingDedupKey(q findingQuerier, findingID int64, key string) (int64, error) {
	if key == "" {
		return 0, nil
	}
	if _, err := q.Exec(`SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key); err != nil {
		return 0, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		var canonicalID int64
		var status string
		err := q.QueryRow(`SELECT id, COALESCE(status,'pending') FROM findings
WHERE dedup_key=$1 AND id<>$2 FOR UPDATE`, key, findingID).Scan(&canonicalID, &status)
		if err == sql.ErrNoRows {
			_, err = q.Exec(`UPDATE findings SET dedup_key=$1 WHERE id=$2 AND duplicate_of IS NULL`, key, findingID)
			return 0, err
		}
		if err != nil {
			return 0, err
		}
		if dismissesFindingDedup(status) {
			if err := releaseFindingDedupKey(q, canonicalID, key); err != nil {
				return 0, err
			}
			continue
		}
		if _, err := q.Exec(`UPDATE findings SET dedup_key='', duplicate_of=$1 WHERE id=$2 AND duplicate_of IS NULL`, canonicalID, findingID); err != nil {
			return 0, err
		}
		if err := reparentFindingDescendants(q, findingID, canonicalID); err != nil {
			return 0, err
		}
		return canonicalID, nil
	}
	return 0, fmt.Errorf("could not restore finding identity after concurrent changes")
}

// findingFingerprint is the cross-task identity of an agent finding. It is
// deliberately versioned (fp3) so a changed policy never silently rewrites
// existing rows; the one-time repair recomputes existing rows under this rule. Severity is not part of
// identity: re-rating the same issue must not create a second finding. The
// anchored assets, normalized vulnerability class/name and the evidence's
// host+path (plus query *names*, never values) identify the observation.
// Findings with no asset anchor include the task id: without an owner there is
// no safe cross-task merge.
func findingFingerprint(vulnclass, name, severity, summary, evidence string, assetIDs []int64, taskID int64, assetRefIDs ...int64) string {
	class := canonicalFindingClass(vulnclass)
	if class == "" || (taskID <= 0 && len(assetIDs) == 0 && len(assetRefIDs) == 0) {
		return ""
	}
	subject := findingEvidenceSubject(evidence, summary)
	parameters := findingEvidenceParameters(evidence, summary)
	if subject == "" && parameters == "" {
		return ""
	}
	ids := append([]int64(nil), assetIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	refs := append([]int64(nil), assetRefIDs...)
	sort.Slice(refs, func(i, j int) bool { return refs[i] < refs[j] })
	parts := []string{
		"fp3",
		class,
	}
	seen := map[int64]bool{}
	assetCount := 0
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		assetCount++
		parts = append(parts, "asset:"+strconv.FormatInt(id, 10))
	}
	seenRefs := map[int64]bool{}
	refCount := 0
	for _, id := range refs {
		if id <= 0 || seenRefs[id] {
			continue
		}
		seenRefs[id] = true
		refCount++
		parts = append(parts, "ref:"+strconv.FormatInt(id, 10))
	}
	if assetCount == 0 && refCount == 0 {
		parts = append(parts, "task:"+strconv.FormatInt(taskID, 10))
	}
	parts = append(parts, "subject:"+subject)
	parts = append(parts, "params:"+parameters)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return "fp3:" + hex.EncodeToString(sum[:])
}

func normalizeFindingToken(raw string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(raw))), " ")
}

// canonicalFindingClass folds the common spellings of a vulnerability family
// so "XSS", "Cross-Site Scripting" and "cross site scripting" share a key.
func canonicalFindingClass(raw string) string {
	return canonicalFindingText(raw)
}

// canonicalFindingName normalizes a model-written title. Filler and
// report-style words are dropped, so "Possible Reflected XSS in the search
// parameter" and "Reflected cross-site scripting (search)" converge.
func canonicalFindingName(raw string) string {
	return canonicalFindingText(raw)
}

var findingAliases = []struct{ from, to string }{
	{"cross site scripting", "xss"},
	{"cross-site scripting", "xss"},
	{"cross site script", "xss"},
	{"sql injection", "sqli"},
	{"server side request forgery", "ssrf"},
	{"server-side request forgery", "ssrf"},
	{"remote code execution", "rce"},
	{"local file inclusion", "lfi"},
	{"remote file inclusion", "rfi"},
	{"directory traversal", "path traversal"},
	{"open redirection", "open redirect"},
	{"insecure direct object reference", "idor"},
	{"broken object level authorization", "bola"},
	{"broken access control", "access control"},
}

var findingFillerWords = map[string]bool{
	"a": true, "an": true, "the": true, "in": true, "on": true, "at": true,
	"via": true, "through": true, "to": true, "of": true, "for": true, "and": true,
	"parameter": true, "param": true, "possible": true, "potential": true,
	"confirmed": true, "detected": true, "found": true, "issue": true,
	"vulnerability": true, "vulnerable": true, "appears": true, "seems": true,
}

func canonicalFindingText(raw string) string {
	text := normalizeFindingToken(raw)
	for _, alias := range findingAliases {
		text = strings.ReplaceAll(text, alias.from, alias.to)
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return ' '
	}, text)
	words := strings.Fields(text)
	out := words[:0]
	for _, word := range words {
		if findingFillerWords[word] {
			continue
		}
		out = append(out, word)
	}
	if len(out) == 0 {
		return normalizeFindingToken(raw)
	}
	return strings.Join(out, " ")
}

// findingEvidenceSubject pulls the most stable location out of a proof blob.
// HTTP(S) URLs are reduced to host+path, and method/path evidence is reduced to
// a normalized route. Free text alone is not enough to create an identity.
func findingEvidenceSubject(evidence, summary string) string {
	for _, source := range []string{evidence, summary} {
		lower := strings.ToLower(source)
		for _, prefix := range []string{"https://", "http://"} {
			idx := strings.Index(lower, prefix)
			if idx < 0 {
				continue
			}
			raw := source[idx:]
			if end := strings.IndexAny(raw, " \t\r\n\"'<>`"); end >= 0 {
				raw = raw[:end]
			}
			if u, err := url.Parse(raw); err == nil && u.Host != "" {
				path := strings.ToLower(u.EscapedPath())
				for strings.Contains(path, "//") {
					path = strings.ReplaceAll(path, "//", "/")
				}
				path = strings.TrimSuffix(path, "/")
				if path == "" {
					path = "/"
				}
				host := strings.ToLower(strings.TrimSuffix(u.Host, "."))
				return host + path
			}
		}
		for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options"} {
			marker := method + " "
			idx := strings.Index(lower, marker)
			if idx < 0 {
				continue
			}
			raw := strings.TrimSpace(source[idx+len(marker):])
			if end := strings.IndexAny(raw, " \t\r\n\"'<>`"); end >= 0 {
				raw = raw[:end]
			}
			u, err := url.ParseRequestURI(raw)
			if err != nil || !strings.HasPrefix(u.Path, "/") || u.Path == "/" {
				continue
			}
			path := strings.ToLower(u.EscapedPath())
			for strings.Contains(path, "//") {
				path = strings.ReplaceAll(path, "//", "/")
			}
			return "path:" + strings.TrimSuffix(path, "/")
		}
	}
	return ""
}

// findingEvidenceParameters returns the sorted query parameter names from the
// first URL in the evidence. Values are intentionally excluded: a new payload
// is a new observation, not a new vulnerability.
func findingEvidenceParameters(evidence, summary string) string {
	for _, source := range []string{evidence, summary} {
		lower := strings.ToLower(source)
		for _, prefix := range []string{"https://", "http://"} {
			idx := strings.Index(lower, prefix)
			if idx < 0 {
				continue
			}
			raw := source[idx:]
			if end := strings.IndexAny(raw, " \t\r\n\"'<>`"); end >= 0 {
				raw = raw[:end]
			}
			u, err := url.Parse(raw)
			if err != nil || u.RawQuery == "" {
				continue
			}
			values, err := url.ParseQuery(u.RawQuery)
			if err != nil {
				continue
			}
			names := make([]string, 0, len(values))
			for name := range values {
				names = append(names, strings.ToLower(name))
			}
			sort.Strings(names)
			return strings.Join(names, "&")
		}
	}
	return ""
}

// findingSelectCols is the column list (with task_description join) every finding
// list query selects, so scanFinding stays in sync across callers.
const findingSelectCols = `f.id, f.task_id, f.node_id, f.vulnclass, COALESCE(f.name, ''), f.severity, f.summary,
	       f.evidence, f.worker, f.asset_ids, COALESCE(f.status, 'pending'), COALESCE(f.report_state, 'none'), f.created_at,
	       COALESCE(t.description, '') AS task_description, f.evidence_version, f.report_evidence_version,
	       f.poe_level, COALESCE(f.verification_status, 'unverified'), COALESCE(f.verification_note, ''),
	       f.counterevidence, f.confidence_rationale,
 (SELECT count(*) FROM finding_traffic_bindings b WHERE b.finding_id=f.id),
	       COALESCE(f.fingerprint, ''), f.duplicate_of`

// scanFindings materializes rows selected via findingSelectCols.
func scanFindings(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]*DBFinding, error) {
	var out []*DBFinding
	for rows.Next() {
		f := &DBFinding{}
		var aidsJSON string
		var duplicateOf sql.NullInt64
		if err := rows.Scan(&f.ID, &f.TaskID, &f.NodeID, &f.VulnClass, &f.Name, &f.Severity,
			&f.Summary, &f.Evidence, &f.Worker, &aidsJSON, &f.Status, &f.ReportState, &f.CreatedAt, &f.TaskDescription, &f.EvidenceVersion, &f.ReportEvidenceVersion, &f.PoELevel, &f.VerificationStatus, &f.VerificationNote, &f.Counterevidence, &f.ConfidenceRationale, &f.TrafficCount, &f.Fingerprint, &duplicateOf); err != nil {
			return nil, err
		}
		if duplicateOf.Valid {
			id := duplicateOf.Int64
			f.DuplicateOf = &id
		}
		_ = json.Unmarshal([]byte(aidsJSON), &f.AssetIDs)
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListFindings returns all findings (newest first), joined with task description.
// Kept for the dashboard's summary; the paginated findings page uses ListFindingsPage.
func (d *DB) ListFindings(limit int) ([]*DBFinding, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.Query(`
		SELECT `+findingSelectCols+`
		FROM findings f
		LEFT JOIN tasks t ON f.task_id = t.id
		WHERE f.duplicate_of IS NULL
		ORDER BY f.created_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanFindings(rows)
	if err != nil {
		return nil, err
	}
	if err := d.hydrateFindingRefs(out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindingFilter narrows a paginated findings query. Empty-string fields mean "no
// filter on that column". Sort is "severity" (severity desc, then newest) or
// anything else (newest first).
type FindingFilter struct {
	Severity           string // high | medium | low
	Status             string // pending | false_positive | ignored | resolved
	ReportState        string // none | submitted | accepted | rejected | duplicate
	VerificationStatus string // verified | unverified | blocked | not_assessed | false_positive
	VulnClass          string
	TaskID             string // task id (in string form; empty/invalid = do not filter by task)
	Query              string // fuzzy search keyword over name/class/summary/evidence/report body
	Sort               string // "severity" | "time"
	// AssetScope is a node key of the asset tree (a:<id> / c:<id> / r:<domain> /
	// __none__); selecting a node means selecting its whole subtree.
	// Empty = do not filter by asset.
	AssetScope string
	// Company narrows to one company (the sidebar switcher), independent of
	// AssetScope so the asset tree keeps it. A finding belongs to company C when
	// one of its live assets has company_id = C, or, when it has no live asset,
	// when its task has a task_scope row of kind 'company' for C. A finding with
	// no live asset and no such task scope shows only under "all companies".
	// A company id that does not exist, or is not a number, matches nothing.
	// Empty = do not filter by company. An AssetScope of c:<id> means the same.
	Company string

	// The three below are resolved from AssetScope by applyAssetScope; callers
	// do not set them.
	assetIDs  []int64 // all asset ids in the subtree
	assetNone bool    // only findings with "unlinked assets"
	assetMiss bool    // the selected node does not exist under the current filter → result is always empty

	// The three below are resolved from Company by resolveCompany.
	companyID       int64   // > 0 once resolved to an existing company
	companyAssetIDs []int64 // the assets that company owns
	companyMiss     bool    // unknown or non-numeric company → result is always empty

	// IncludeDuplicates surfaces later observations that point at a canonical
	// finding. Lists, stats, the asset tree and exports hide them by default so
	// one issue counts once; the UI can opt in to show the full history.
	IncludeDuplicates bool
}

// FindingUnassignedTask is the task filter sentinel for findings whose task is
// absent. That includes rows created without a task and rows retained after their
// originating task was deleted (the findings FK is ON DELETE SET NULL).
const FindingUnassignedTask = "__unassigned__"

// where builds the WHERE clause (shared by the page and count queries) plus its
// positional args. All values are parameterized; Query also escapes ILIKE
// wildcards so user input is always matched literally.
func (f FindingFilter) where() (string, []any) {
	var conds []string
	var args []any
	if !f.IncludeDuplicates {
		conds = append(conds, "f.duplicate_of IS NULL")
	}
	add := func(col, val string) {
		if val == "" {
			return
		}
		args = append(args, val)
		conds = append(conds, fmt.Sprintf("f.%s = $%d", col, len(args)))
	}
	add("severity", f.Severity)
	add("status", f.Status)
	add("report_state", f.ReportState)
	add("verification_status", f.VerificationStatus)
	add("vulnclass", f.VulnClass)
	// task_id is a bigint column, compared as an integer (it cannot go through
	// the text add above); empty/invalid values are ignored.
	if f.TaskID == FindingUnassignedTask {
		conds = append(conds, "(f.task_id IS NULL OR t.id IS NULL)")
	} else if tid, err := strconv.ParseInt(f.TaskID, 10, 64); err == nil && tid > 0 {
		args = append(args, tid)
		conds = append(conds, fmt.Sprintf("f.task_id = $%d", len(args)))
	}
	// Asset filter: asset_ids is a jsonb array; @> ANY(...) can use
	// idx_findings_asset_ids.
	switch {
	case f.assetMiss:
		conds = append(conds, "FALSE")
	case f.assetNone:
		// "Unlinked assets" = asset_ids is empty, or none of the ids inside it
		// exist in the assets table anymore (the assets were deleted). Both go
		// into the asset tree's unlinked bucket, and must be matched here too,
		// otherwise the bucket's count would exceed the rows found after
		// clicking through.
		conds = append(conds, `(
			jsonb_array_length(COALESCE(f.asset_ids, '[]'::jsonb)) = 0
			OR NOT EXISTS (
				SELECT 1 FROM jsonb_array_elements_text(f.asset_ids) e(v)
				JOIN assets a ON a.id = e.v::bigint
			)
		)`)
	case len(f.assetIDs) > 0:
		args = append(args, assetIDContainments(f.assetIDs))
		conds = append(conds, fmt.Sprintf("f.asset_ids @> ANY($%d::jsonb[])", len(args)))
	}
	// Company filter, ANDed with the asset filter above.
	switch {
	case f.companyMiss:
		conds = append(conds, "FALSE")
	case f.companyID > 0:
		anchored := "FALSE" // a company that owns no asset yet
		if len(f.companyAssetIDs) > 0 {
			args = append(args, assetIDContainments(f.companyAssetIDs))
			anchored = fmt.Sprintf("f.asset_ids @> ANY($%d::jsonb[])", len(args))
		}
		// No live asset: attributed through the task's company scope only.
		args = append(args, f.companyID)
		conds = append(conds, fmt.Sprintf(`(%s
			OR ((
				jsonb_array_length(COALESCE(f.asset_ids, '[]'::jsonb)) = 0
				OR NOT EXISTS (
					SELECT 1 FROM jsonb_array_elements_text(f.asset_ids) e(v)
					JOIN assets a ON a.id = e.v::bigint
				)
			) AND EXISTS (
				SELECT 1 FROM task_scope ts
				WHERE ts.task_id = f.task_id AND ts.kind = 'company' AND ts.company_id = $%d
			)))`, anchored, len(args)))
	}
	if query := strings.TrimSpace(f.Query); query != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
		args = append(args, "%"+escaped+"%")
		placeholder := fmt.Sprintf("$%d", len(args))
		conds = append(conds, fmt.Sprintf(`(
			COALESCE(f.name, '') ILIKE %s ESCAPE '\' OR
			f.vulnclass ILIKE %s ESCAPE '\' OR
			f.summary ILIKE %s ESCAPE '\' OR
			f.evidence ILIKE %s ESCAPE '\' OR
			COALESCE(f.report, '') ILIKE %s ESCAPE '\' OR
			COALESCE(f.report_zh, '') ILIKE %s ESCAPE '\'
		)`, placeholder, placeholder, placeholder, placeholder, placeholder, placeholder))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListFindingsPage returns one page of findings matching the filter, plus the
// total count of matching rows (for the frontend pager). page is 1-based.
func (d *DB) ListFindingsPage(f FindingFilter, page, pageSize int) ([]*DBFinding, int, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	f, err := d.applyAssetScope(f)
	if err != nil {
		return nil, 0, err
	}
	where, args := f.where()

	var total int
	if err := d.QueryRow(`SELECT COUNT(*) FROM findings f LEFT JOIN tasks t ON f.task_id=t.id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	// Avoid overflowing (page-1)*pageSize for an arbitrarily large page number.
	// Once the requested page is beyond the exact count, no data query is needed.
	if total == 0 || page > (total-1)/pageSize+1 {
		return []*DBFinding{}, total, nil
	}

	order := f.orderBy()
	pageArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	q := fmt.Sprintf(`
		SELECT %s
		FROM findings f
		LEFT JOIN tasks t ON f.task_id = t.id%s
		ORDER BY %s
		LIMIT $%d OFFSET $%d`, findingSelectCols, where, order, len(args)+1, len(args)+2)
	rows, err := d.Query(q, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanFindings(rows)
	if err != nil {
		return nil, 0, err
	}
	if err = d.hydrateFindingRefs(out); err != nil {
		return nil, 0, err
	}
	return out, total, err
}

// ListFindingsFiltered returns up to limit findings matching f, newest first,
// without the total count. The dashboard aggregates from it and needs no count.
func (d *DB) ListFindingsFiltered(f FindingFilter, limit int) ([]*DBFinding, error) {
	if limit <= 0 {
		limit = 500
	}
	f, err := d.applyAssetScope(f)
	if err != nil {
		return nil, err
	}
	where, args := f.where()
	q := fmt.Sprintf(`
		SELECT %s
		FROM findings f
		LEFT JOIN tasks t ON f.task_id = t.id%s
		ORDER BY %s
		LIMIT $%d`, findingSelectCols, where, f.orderBy(), len(args)+1)
	rows, err := d.Query(q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanFindings(rows)
	if err != nil {
		return nil, err
	}
	if err := d.hydrateFindingRefs(out); err != nil {
		return nil, err
	}
	return out, nil
}

// orderBy is the list order: severity first when asked, newest first otherwise.
func (f FindingFilter) orderBy() string {
	if f.Sort == "severity" {
		// critical > high > medium > low > others, then newest first.
		return `CASE f.severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END DESC, f.created_at DESC, f.id DESC`
	}
	return "f.created_at DESC, f.id DESC"
}

// FindingGroup is one task-level bucket in the global findings view. TaskID is
// nil for both findings that never had a task and findings retained after task
// deletion; those records intentionally share one "unassigned/deleted" bucket.
type FindingGroup struct {
	TaskID          *int64    `json:"task_id"`
	TaskName        string    `json:"task_name"` // optional task name; empty = unnamed
	TaskDescription string    `json:"task_description"`
	TaskStatus      string    `json:"task_status"`
	Count           int       `json:"count"`
	Critical        int       `json:"critical"`
	High            int       `json:"high"`
	Medium          int       `json:"medium"`
	Low             int       `json:"low"`
	LastFoundAt     time.Time `json:"last_found_at"`
}

// ListFindingGroups returns a page of task groups matching the same filters as
// ListFindingsPage. The group count and finding count are independent totals so
// clients can page groups without losing the exact export/selection count.
func (d *DB) ListFindingGroups(f FindingFilter, page, pageSize int) ([]FindingGroup, int, int, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	f, err := d.applyAssetScope(f)
	if err != nil {
		return nil, 0, 0, err
	}
	where, args := f.where()
	grouped := ` FROM findings f LEFT JOIN tasks t ON f.task_id=t.id` + where +
		` GROUP BY t.id, t.name, t.description, t.status, t.paused, t.queued`

	var groupTotal, findingTotal int
	countQuery := `SELECT COUNT(*), COALESCE(SUM(finding_count),0) FROM (` +
		`SELECT COUNT(*) AS finding_count` + grouped + `) grouped_findings`
	if err := d.QueryRow(countQuery, args...).Scan(&groupTotal, &findingTotal); err != nil {
		return nil, 0, 0, err
	}
	if groupTotal == 0 || page > (groupTotal-1)/pageSize+1 {
		return []FindingGroup{}, groupTotal, findingTotal, nil
	}

	order := "MAX(f.created_at) DESC, t.id DESC NULLS LAST"
	if f.Sort == "severity" {
		order = `MAX(CASE f.severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END) DESC, MAX(f.created_at) DESC, t.id DESC NULLS LAST`
	}
	pageArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	query := fmt.Sprintf(`SELECT t.id, COALESCE(t.name,''), COALESCE(t.description,''), COALESCE(
		CASE
			WHEN t.status IN ('done','failed','timeout') THEN t.status
			WHEN t.queued THEN 'queued'
			WHEN t.paused THEN 'paused'
			ELSE t.status
		END, ''),
		COUNT(*),
		COUNT(*) FILTER (WHERE f.severity='critical'),
		COUNT(*) FILTER (WHERE f.severity='high'),
		COUNT(*) FILTER (WHERE f.severity='medium'),
		COUNT(*) FILTER (WHERE f.severity='low'),
		MAX(f.created_at)%s
		ORDER BY %s LIMIT $%d OFFSET $%d`, grouped, order, len(args)+1, len(args)+2)
	rows, err := d.Query(query, pageArgs...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	groups := []FindingGroup{}
	for rows.Next() {
		var group FindingGroup
		var taskID sql.NullInt64
		if err := rows.Scan(&taskID, &group.TaskName, &group.TaskDescription, &group.TaskStatus, &group.Count,
			&group.Critical, &group.High, &group.Medium, &group.Low, &group.LastFoundAt); err != nil {
			return nil, 0, 0, err
		}
		if taskID.Valid {
			id := taskID.Int64
			group.TaskID = &id
		}
		groups = append(groups, group)
	}
	return groups, groupTotal, findingTotal, rows.Err()
}

// ErrFindingOriginUnavailable means a retained finding no longer has a live
// owning task and finding node from which a follow-up intent can be derived.
var ErrFindingOriginUnavailable = errors.New("finding origin is no longer available")

// AddFindingFollowUpIntent atomically creates a priority-10 human intent from a
// live finding node, copies that finding's asset anchors, records the
// finding --derived_from--> intent lineage edge, and persists its audit activity.
// The returned activity is the committed row and can be broadcast as-is without
// calling AppendActivity again.
func (s *ExplorationStore) AddFindingFollowUpIntent(findingID, findingNodeID int64, description string, audit Activity) (int64, Activity, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, Activity{}, err
	}
	defer tx.Rollback()

	var liveNodeID int64
	err = tx.QueryRow(`SELECT n.id
		FROM findings f
		JOIN tasks t ON t.id=f.task_id
		JOIN exploration_nodes n ON n.id=f.node_id AND n.exploration_id=t.exploration_id
		WHERE f.id=$1 AND f.node_id=$2 AND t.exploration_id=$3 AND n.kind='finding'
		FOR SHARE OF f, t, n`, findingID, findingNodeID, s.expID).Scan(&liveNodeID)
	if err == sql.ErrNoRows {
		return 0, Activity{}, ErrFindingOriginUnavailable
	}
	if err != nil {
		return 0, Activity{}, err
	}

	anchors := []int64{}
	anchorRows, err := tx.Query(`SELECT asset_id FROM exploration_anchors WHERE node_id=$1 ORDER BY asset_id`, liveNodeID)
	if err != nil {
		return 0, Activity{}, err
	}
	for anchorRows.Next() {
		var assetID int64
		if err := anchorRows.Scan(&assetID); err != nil {
			anchorRows.Close()
			return 0, Activity{}, err
		}
		anchors = append(anchors, assetID)
	}
	if err := anchorRows.Err(); err != nil {
		anchorRows.Close()
		return 0, Activity{}, err
	}
	if err := anchorRows.Close(); err != nil {
		return 0, Activity{}, err
	}

	payload := map[string]any{
		"summary":                description,
		"source_finding_id":      findingID,
		"source_finding_node_id": liveNodeID,
	}
	if len(anchors) > 0 {
		payload["asset_ids"] = anchors
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, Activity{}, err
	}
	var intentID int64
	if err := tx.QueryRow(`INSERT INTO exploration_nodes(exploration_id,kind,payload,priority,state,origin)
		VALUES ($1,'intent',$2,10,'open','human') RETURNING id`, s.expID, raw).Scan(&intentID); err != nil {
		return 0, Activity{}, err
	}
	if _, err := tx.Exec(`INSERT INTO exploration_anchors(node_id,asset_id)
		SELECT $1, asset_id FROM exploration_anchors WHERE node_id=$2
		ON CONFLICT DO NOTHING`, intentID, liveNodeID); err != nil {
		return 0, Activity{}, err
	}
	if _, err := tx.Exec(`INSERT INTO exploration_edges(exploration_id,src_id,rel,dst_id)
		VALUES ($1,$2,$3,$4)`, s.expID, liveNodeID, RelDerivedFrom, intentID); err != nil {
		return 0, Activity{}, err
	}

	audit.NodeID = &intentID
	if summary := strings.TrimSpace(audit.Summary); summary != "" {
		audit.Summary = fmt.Sprintf("%s #%d", summary, intentID)
	} else {
		audit.Summary = ""
	}
	metadata := audit.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	if err := tx.QueryRow(`
INSERT INTO activity(exploration_id, node_id, worker, kind, tool, tool_use_id, is_error, summary, detail, metadata, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens)
VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,NULLIF($8,''),NULLIF($9,''),$10,$11,$12,$13,$14)
RETURNING id, created_at`, s.expID, audit.NodeID, utf8Clean(audit.Worker), utf8Clean(audit.Kind), utf8Clean(audit.Tool), utf8Clean(audit.ToolUseID), audit.IsError,
		utf8Clean(audit.Summary), utf8Clean(audit.Detail), metadata, audit.InputTokens, audit.OutputTokens, audit.CacheReadTokens, audit.CacheWriteTokens).
		Scan(&audit.ID, &audit.CreatedAt); err != nil {
		return 0, Activity{}, err
	}
	audit.Metadata = metadata
	if err := tx.Commit(); err != nil {
		return 0, Activity{}, err
	}
	return intentID, audit, nil
}

// ListFindingsForExport returns findings for the findings page's export
// function, carrying the full report field and unpaginated. When ids is
// non-empty it exports exactly that set of finding ids (selected export),
// ignoring filter; when ids is empty it exports by filter (the current
// filter/everything). The result is ordered by severity descending, then time
// descending, matching the grouping order of the "export summary report".
func (d *DB) ListFindingsForExport(f FindingFilter, ids []int64) ([]*DBFinding, error) {
	const order = `ORDER BY CASE f.severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END DESC, f.created_at DESC`
	cols := findingSelectCols + `, COALESCE(f.report, '')`

	var q string
	var args []any
	if len(ids) > 0 {
		ph := make([]string, len(ids))
		for i, id := range ids {
			ph[i] = fmt.Sprintf("$%d", i+1)
			args = append(args, id)
		}
		q = `SELECT ` + cols + `
			FROM findings f
			LEFT JOIN tasks t ON f.task_id = t.id
			WHERE f.id IN (` + strings.Join(ph, ",") + `)
			` + order
	} else {
		scoped, err := d.applyAssetScope(f)
		if err != nil {
			return nil, err
		}
		where, wargs := scoped.where()
		q = `SELECT ` + cols + `
			FROM findings f
			LEFT JOIN tasks t ON f.task_id = t.id` + where + `
			` + order
		args = wargs
	}

	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*DBFinding
	for rows.Next() {
		f := &DBFinding{}
		var aidsJSON string
		var duplicateOf sql.NullInt64
		if err := rows.Scan(&f.ID, &f.TaskID, &f.NodeID, &f.VulnClass, &f.Name, &f.Severity,
			&f.Summary, &f.Evidence, &f.Worker, &aidsJSON, &f.Status, &f.ReportState, &f.CreatedAt,
			&f.TaskDescription, &f.EvidenceVersion, &f.ReportEvidenceVersion, &f.PoELevel, &f.VerificationStatus, &f.VerificationNote, &f.Counterevidence, &f.ConfidenceRationale, &f.TrafficCount, &f.Fingerprint, &duplicateOf, &f.Report); err != nil {
			return nil, err
		}
		if duplicateOf.Valid {
			id := duplicateOf.Int64
			f.DuplicateOf = &id
		}
		_ = json.Unmarshal([]byte(aidsJSON), &f.AssetIDs)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := d.hydrateFindingRefs(out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindingStats is the whole-table aggregate powering the findings page's stat
// cards and vuln-class filter — computed server-side so it stays exact
// regardless of pagination.
type FindingStats struct {
	Total       int                 `json:"total"`
	Pending     int                 `json:"pending"`
	Submitted   int                 `json:"submitted"`
	Accepted    int                 `json:"accepted"`
	Critical    int                 `json:"critical"`
	High        int                 `json:"high"`
	Medium      int                 `json:"medium"`
	Low         int                 `json:"low"`
	VulnClasses []string            `json:"vulnclasses"`
	Tasks       []FindingTaskOption `json:"tasks"` // tasks that have findings (for the "by task" dropdown)
}

// FindingTaskOption is one entry in the findings page's task filter: a task that
// has at least one finding, with its description and finding count. Description
// is empty when the task has since been deleted (finding rows persist), so the
// frontend falls back to the id.
type FindingTaskOption struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"` // optional task name; empty = unnamed
	Description string `json:"description"`
	Count       int    `json:"count"`
}

// FindingStats returns whole-table counts (by severity, pending, and report
// stage) and the sorted set of distinct vuln classes.
func (d *DB) FindingStats() (*FindingStats, error) {
	return d.FindingStatsForCompany("")
}

// FindingStatsForCompany is FindingStats narrowed by the Company rule of
// FindingFilter, so the stat cards count the same findings as the list. Empty
// company = whole table. A company view leaves out archived (cold) tasks: their
// aggregates carry no asset or company attribution.
func (d *DB) FindingStatsForCompany(company string) (*FindingStats, error) {
	st := &FindingStats{VulnClasses: []string{}, Tasks: []FindingTaskOption{}}
	f, err := d.resolveCompany(FindingFilter{Company: company})
	if err != nil {
		return nil, err
	}
	where, args := f.where()
	and := " WHERE "
	if where != "" {
		and = where + " AND "
	}
	const from = ` FROM findings f LEFT JOIN tasks t ON f.task_id = t.id`
	err = d.QueryRow(`SELECT
		COUNT(*),
		COUNT(*) FILTER (WHERE f.status = 'pending'),
		COUNT(*) FILTER (WHERE f.report_state = 'submitted'),
		COUNT(*) FILTER (WHERE f.report_state = 'accepted'),
		COUNT(*) FILTER (WHERE f.severity = 'critical'),
		COUNT(*) FILTER (WHERE f.severity = 'high'),
		COUNT(*) FILTER (WHERE f.severity = 'medium'),
		COUNT(*) FILTER (WHERE f.severity = 'low')`+from+where, args...).Scan(&st.Total, &st.Pending, &st.Submitted, &st.Accepted, &st.Critical, &st.High, &st.Medium, &st.Low)
	if err != nil {
		return nil, err
	}
	rows, err := d.Query(`SELECT DISTINCT f.vulnclass`+from+and+`f.vulnclass <> '' ORDER BY f.vulnclass`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var vc string
		if err := rows.Scan(&vc); err != nil {
			return nil, err
		}
		st.VulnClasses = append(st.VulnClasses, vc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Task dropdown: tasks that have findings, with description (empty after the
	// task is deleted; the frontend falls back to the id) and count, the most
	// recently found first.
	trows, err := d.Query(`SELECT f.task_id, COALESCE(t.name, ''), COALESCE(t.description, ''), COUNT(*)`+from+and+`f.task_id IS NOT NULL
		GROUP BY f.task_id, t.name, t.description
		ORDER BY MAX(f.created_at) DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var opt FindingTaskOption
		if err := trows.Scan(&opt.ID, &opt.Name, &opt.Description, &opt.Count); err != nil {
			return nil, err
		}
		st.Tasks = append(st.Tasks, opt)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(company) != "" {
		return st, nil
	}
	archived, err := d.archivedTaskAggregates()
	if err != nil {
		return nil, err
	}
	vulnclasses := make(map[string]bool, len(st.VulnClasses))
	for _, vulnclass := range st.VulnClasses {
		vulnclasses[vulnclass] = true
	}
	for _, aggregate := range archived {
		cold := aggregate.FindingStats
		st.Total += cold.Total
		st.Pending += cold.Pending
		st.Submitted += cold.Submitted
		st.Accepted += cold.Accepted
		st.Critical += cold.Critical
		st.High += cold.High
		st.Medium += cold.Medium
		st.Low += cold.Low
		for _, vulnclass := range cold.VulnClasses {
			if vulnclass != "" {
				vulnclasses[vulnclass] = true
			}
		}
	}
	st.VulnClasses = st.VulnClasses[:0]
	for vulnclass := range vulnclasses {
		st.VulnClasses = append(st.VulnClasses, vulnclass)
	}
	sort.Strings(st.VulnClasses)
	return st, nil
}

// GetFinding returns a single finding row (with task_description joined and the
// full Markdown report), or nil when no row has that id. Unlike the list queries
// it also selects `report` and its Chinese translation cache — those columns are
// only needed on the detail page.
func (d *DB) GetFinding(id int64) (*DBFinding, error) {
	f := &DBFinding{}
	var aidsJSON string
	var duplicateOf sql.NullInt64
	err := d.QueryRow(`SELECT `+findingSelectCols+`, COALESCE(f.report, ''), COALESCE(f.report_zh, '')
		FROM findings f
		LEFT JOIN tasks t ON f.task_id = t.id
		WHERE f.id = $1`, id).Scan(
		&f.ID, &f.TaskID, &f.NodeID, &f.VulnClass, &f.Name, &f.Severity,
		&f.Summary, &f.Evidence, &f.Worker, &aidsJSON, &f.Status, &f.ReportState, &f.CreatedAt,
		&f.TaskDescription, &f.EvidenceVersion, &f.ReportEvidenceVersion, &f.PoELevel, &f.VerificationStatus, &f.VerificationNote, &f.Counterevidence, &f.ConfidenceRationale, &f.TrafficCount, &f.Fingerprint, &duplicateOf, &f.Report, &f.ReportZH)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(aidsJSON), &f.AssetIDs)
	if duplicateOf.Valid {
		canonical := duplicateOf.Int64
		f.DuplicateOf = &canonical
	}
	if err := d.hydrateFindingRefs([]*DBFinding{f}); err != nil {
		return nil, err
	}
	return f, nil
}

// DeleteFinding removes a finding entirely: the standalone findings row and its
// originating exploration node (kind='finding'), so it disappears from the
// findings list, the per-task Findings tab, and the exploration graph alike.
// Deleting the node cascades its edges + node_assets and nulls any activity
// referencing it. Returns rows affected (0 = no finding with that id).
func (d *DB) DeleteFinding(id int64) (n int64, err error) {
	err = d.WithEvidenceTx(context.Background(), func(tx *sql.Tx) error {
		if err := LockFindingEvidenceTx(tx, id, nil); err != nil {
			if errors.Is(err, ErrFindingNotFound) {
				return nil
			}
			return err
		}
		if err := rehomeFindingDedupRootsTx(context.Background(), tx, []int64{id}); err != nil {
			return err
		}
		var nodeID sql.NullInt64
		if err := tx.QueryRow(`DELETE FROM findings WHERE id=$1 RETURNING node_id`, id).Scan(&nodeID); err != nil {
			return err
		}
		if nodeID.Valid {
			if _, err := tx.Exec(`DELETE FROM exploration_nodes WHERE id=$1 AND kind='finding'`, nodeID.Int64); err != nil {
				return err
			}
		}
		n = 1
		return nil
	})
	return
}

// DeleteFindingsByTask removes all findings rows of a task. The originating
// exploration finding nodes are cascade-deleted separately when the task's
// exploration subgraph is dropped. Returns rows deleted.
func (d *DB) DeleteFindingsByTask(taskID int64) (int64, error) {
	tx, err := d.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM findings WHERE task_id=$1 ORDER BY id`, taskID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rehomeFindingDedupRootsTx(context.Background(), tx, ids); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`DELETE FROM findings WHERE task_id=$1`, taskID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// SetFindingStatus updates one finding's triage state and mirrors it onto the
// originating exploration node's payload under "status" (same path as
// setFindingCol). Agents read that node; the findings row alone is not enough.
// Returns rows affected.
//
// Low-level setter: it does not register a push event. Production code changing
// status should go through SetFindingStatusWithNotify — calling this function
// directly silently disables the "status change push". It is kept so tests that
// do not care about notifications (parameter validation, retest flows) can
// drive the status on their own.
func (d *DB) SetFindingStatus(id int64, status string) (int64, error) {
	ctx := context.Background()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var identityLockKey string
	var identityBypass bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(dedup_key,''), COALESCE(fingerprint,'')), dedup_bypass
FROM findings WHERE id=$1`, id).Scan(&identityLockKey, &identityBypass)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if identityLockKey != "" && !identityBypass {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, identityLockKey); err != nil {
			return 0, err
		}
	}
	var nodeID sql.NullInt64
	var dedupKey, fingerprint string
	var duplicateOf sql.NullInt64
	var dedupBypass bool
	err = tx.QueryRowContext(ctx, `UPDATE findings SET status=$1 WHERE id=$2
RETURNING node_id, dedup_key, COALESCE(fingerprint,''), duplicate_of, dedup_bypass`, status, id).
		Scan(&nodeID, &dedupKey, &fingerprint, &duplicateOf, &dedupBypass)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if dedupKey != "" && dismissesFindingDedup(status) {
		if err := releaseFindingDedupKey(tx, id, dedupKey); err != nil {
			return 0, err
		}
	}
	if dedupKey == "" && !duplicateOf.Valid && !dedupBypass && !dismissesFindingDedup(status) && fingerprint != "" {
		canonicalID, err := restoreFindingDedupKey(tx, id, fingerprint)
		if err != nil {
			return 0, err
		}
		if canonicalID > 0 {
			duplicateOf = sql.NullInt64{Int64: canonicalID, Valid: true}
		}
	}
	if nodeID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes
			SET payload = jsonb_set(payload, '{status}', to_jsonb($1::text))
			WHERE id = $2`, status, nodeID.Int64); err != nil {
			return 0, err
		}
		if duplicateOf.Valid {
			var canonicalNodeID sql.NullInt64
			if err := tx.QueryRowContext(ctx, `SELECT node_id FROM findings WHERE id=$1`, duplicateOf.Int64).Scan(&canonicalNodeID); err != nil {
				return 0, err
			}
			patch := map[string]any{"duplicate_of": duplicateOf.Int64}
			if canonicalNodeID.Valid {
				patch["duplicate_of_node_id"] = canonicalNodeID.Int64
			}
			patchJSON, _ := json.Marshal(patch)
			if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes SET payload=payload || $1::jsonb WHERE id=$2`, string(patchJSON), nodeID.Int64); err != nil {
				return 0, err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes SET payload=payload-'duplicate_of'-'duplicate_of_node_id' WHERE id=$1`, nodeID.Int64); err != nil {
			return 0, err
		}
		if FindingStatusInvalidatesGoal(status) {
			if err := reopenGoalsProvedByNodeTx(ctx, tx, nodeID.Int64); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return 1, nil
}

// SetFindingReportState updates one finding's report stage and mirrors it onto
// the originating exploration node's payload under "report_state". It does not
// register a status-change notification: report_state is a workflow stage, not
// a triage verdict. Returns rows affected.
func (d *DB) SetFindingReportState(id int64, state string) (int64, error) {
	return d.setFindingCol(id, "report_state", "report_state", state)
}

// FindingReportStateBatchResult is one id's outcome in a bulk report-stage update.
type FindingReportStateBatchResult struct {
	ID      int64  `json:"id"`
	From    string `json:"from,omitempty"`
	Found   bool   `json:"found"`
	Changed bool   `json:"changed"`
}

// SetFindingReportStates updates several findings to the same report stage in
// one transaction. Unknown ids come back as found=false instead of hiding the
// others; a database error rolls the whole batch back. No notification event
// is written — status-change pushes stay on findings.status.
func (d *DB) SetFindingReportStates(ctx context.Context, ids []int64, state string) ([]FindingReportStateBatchResult, error) {
	out := make([]FindingReportStateBatchResult, 0, len(ids))
	err := d.WithEvidenceTx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			from, found, changed, err := setFindingReportStateTx(ctx, tx, id, state)
			if err != nil {
				return err
			}
			out = append(out, FindingReportStateBatchResult{ID: id, From: from, Found: found, Changed: changed})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func setFindingReportStateTx(ctx context.Context, tx *sql.Tx, id int64, state string) (from string, found bool, changed bool, err error) {
	var nodeID sql.NullInt64
	scanErr := tx.QueryRowContext(ctx, `SELECT COALESCE(report_state,'none'), node_id
FROM findings WHERE id=$1 FOR UPDATE`, id).Scan(&from, &nodeID)
	if scanErr == sql.ErrNoRows {
		return "", false, false, nil
	}
	if scanErr != nil {
		return "", false, false, scanErr
	}
	found = true
	if from == state {
		return from, true, false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET report_state=$2 WHERE id=$1`, id, state); err != nil {
		return from, true, false, err
	}
	if nodeID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes
			SET payload = jsonb_set(payload, '{report_state}', to_jsonb($1::text))
			WHERE id = $2`, state, nodeID.Int64); err != nil {
			return from, true, false, err
		}
	}
	return from, true, true, nil
}

// SetFindingReportByNodeID sets the Markdown report on the standalone finding row
// whose node_id matches — report_finding returns that node id, so an agent tool
// can address the finding it just created. Returns rows affected (0 when no row).
func (d *DB) SetFindingReportByNodeID(nodeID int64, report string) (int64, error) {
	return d.SetFindingReportVersionByNodeID(context.Background(), nodeID, report, nil)
}

// SetFindingReportZHIfReport caches a Chinese translation only when report still
// equals the exact body the translation was produced from. That compare-and-set
// prevents a slow translation from overwriting the translation of a newer
// report that arrived while the model was running. Returns rows affected (0
// when the finding no longer exists or its report changed).
func (d *DB) SetFindingReportZHIfReport(id int64, report, reportZH string) (int64, error) {
	res, err := d.Exec(`UPDATE findings SET report_zh=$1 WHERE id=$2 AND report=$3`, reportZH, id, report)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// setFindingCol updates one text column on the standalone finding row AND mirrors
// the new value into the originating exploration node's payload under jsonKey, so the
// per-task Findings tab (which reads the node payload, not this table) stays in sync.
// Returns rows affected (0 when no finding has that id); the node sync is best-effort.
// col and jsonKey MUST be trusted constants (they are interpolated into SQL) — never
// pass user input.
func (d *DB) setFindingCol(id int64, col, jsonKey, val string) (int64, error) {
	var nodeID *int64
	err := d.QueryRow(`UPDATE findings SET `+col+`=$1 WHERE id=$2 RETURNING node_id`, val, id).Scan(&nodeID)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if nodeID != nil {
		_, _ = d.Exec(`UPDATE exploration_nodes
			SET payload = jsonb_set(payload, '{`+jsonKey+`}', to_jsonb($1::text))
			WHERE id = $2`, val, *nodeID)
	}
	return 1, nil
}

// SetFindingSeverity updates one finding's severity (+ node payload sync). Returns
// rows affected (0 when no finding has that id).
func (d *DB) SetFindingSeverity(id int64, severity string) (int64, error) {
	return d.setFindingCol(id, "severity", "severity", severity)
}

// SetFindingName updates one finding's vulnerability name (+ node payload
// sync). Empty name is allowed — the frontend falls back to the vuln class for
// display.
func (d *DB) SetFindingName(id int64, name string) (int64, error) {
	return d.setFindingCol(id, "name", "name", name)
}

// SetFindingVulnClass updates one finding's vulnerability class (+ node payload sync).
func (d *DB) SetFindingVulnClass(id int64, vulnclass string) (int64, error) {
	return d.setFindingCol(id, "vulnclass", "vulnclass", vulnclass)
}

// FindingMeta is the standalone-row data (id, triage state, anchored assets) the
// per-task view grafts onto its exploration-node findings.
//
// It stays deliberately lean: the task findings list calls FindingMetaByNodeID for
// up to a few hundred nodes per page and renders none of the proof-strength fields,
// so the multi-KB report body and the two prose attestations must not ride along on
// this query. The report path uses FindingQualityByNodeID instead.
type FindingMeta struct {
	TrafficCount int

	ID          int64
	Status      string
	DuplicateOf *int64
	AssetIDs    []int64
	AssetRefs   []AssetRefSummary
}

// FindingQuality is the report-only view of one standalone row: the triage meta
// plus the proof-strength fields, the reporter-written body and the two evidence
// versions that decide whether that body still describes the current evidence.
//
// VerificationNote / Counterevidence / ConfidenceRationale are optional; "" means
// "not given" and stays distinguishable from an empty assertion. Report "" means
// the reporter never wrote one.
type FindingQuality struct {
	FindingMeta

	PoeLevel              int
	VerificationStatus    string
	VerificationNote      string
	Counterevidence       string
	ConfidenceRationale   string
	Report                string
	EvidenceVersion       int64
	ReportEvidenceVersion int64
}

// ReportStale reports whether the stored report predates the evidence it
// describes: it was written against an older evidence version, so it must be read
// as outdated rather than as the current claim.
func (q FindingQuality) ReportStale() bool {
	return q.Report != "" && q.EvidenceVersion != q.ReportEvidenceVersion
}

// FindingMetaByNodeID maps a task's finding node ids to their standalone-row
// metadata (status + anchored asset ids) via the asset store, so callers holding
// only an AssetStore (e.g. the agent ToolSet) can reach it without a raw *DB.
func (a *AssetStore) FindingMetaByNodeID(taskID int64) (map[int64]FindingMeta, error) {
	return a.db.FindingMetaByNodeID(taskID)
}

// FindingMetaByNodeID maps a task's finding node ids to their standalone-row
// metadata, so the per-task view (which reads exploration nodes) can show and
// edit the same status — and the same anchored assets — as the global findings
// page.
func (d *DB) FindingMetaByNodeID(taskID int64) (map[int64]FindingMeta, error) {
	out := map[int64]FindingMeta{}
	if taskID <= 0 {
		return out, nil
	}
	rows, err := d.Query(`SELECT node_id, id, COALESCE(status,'pending'), asset_ids, `+findingTrafficCountCol+`, duplicate_of
		FROM findings
		WHERE task_id=$1 AND node_id IS NOT NULL`, taskID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var nid int64
		var m FindingMeta
		var aidsJSON string
		var duplicateOf sql.NullInt64
		if err := rows.Scan(&nid, &m.ID, &m.Status, &aidsJSON, &m.TrafficCount, &duplicateOf); err != nil {
			return out, err
		}
		if duplicateOf.Valid {
			id := duplicateOf.Int64
			m.DuplicateOf = &id
		}
		_ = json.Unmarshal([]byte(aidsJSON), &m.AssetIDs)
		out[nid] = m
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(out))
	byID := make(map[int64]int64, len(out))
	for nid, m := range out {
		ids = append(ids, m.ID)
		byID[m.ID] = nid
	}
	refs, err := d.findingRefsByIDs(ids)
	if err != nil {
		return out, err
	}
	for findingID, nid := range byID {
		m := out[nid]
		m.AssetRefs = refs[findingID]
		out[nid] = m
	}
	return out, nil
}

// findingTrafficCountCol is the per-row bound-evidence count, spelled once so both
// node-id lookups count the same way.
const findingTrafficCountCol = `(SELECT count(*) FROM finding_traffic_bindings b WHERE b.finding_id=findings.id)`

// FindingQualityByNodeID maps a task's finding node ids to everything the report
// renders about them: triage meta, poe level, verification state and note, the two
// attestations, the reporter-written body and both evidence versions. One query,
// because the report shows all of it together and a report render is a single
// on-demand document.
//
// The column order below is load-bearing: it is the FindingMetaByNodeID order
// followed by the report-only columns, so the Scan target order can be checked
// column by column against the SELECT instead of being guessed.
func (d *DB) FindingQualityByNodeID(taskID int64) (map[int64]FindingQuality, error) {
	out := map[int64]FindingQuality{}
	if taskID <= 0 {
		return out, nil
	}
	rows, err := d.Query(`SELECT node_id, id, COALESCE(status,'pending'), asset_ids, `+findingTrafficCountCol+`, duplicate_of,
			COALESCE(poe_level,0), COALESCE(verification_status,'unverified'), COALESCE(verification_note,''), COALESCE(counterevidence,''), COALESCE(confidence_rationale,''),
			evidence_version, report_evidence_version, COALESCE(report,'')
		FROM findings
		WHERE task_id=$1 AND node_id IS NOT NULL`, taskID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var nid int64
		var q FindingQuality
		var aidsJSON string
		var duplicateOf sql.NullInt64
		if err := rows.Scan(&nid, &q.ID, &q.Status, &aidsJSON, &q.TrafficCount, &duplicateOf,
			&q.PoeLevel, &q.VerificationStatus, &q.VerificationNote, &q.Counterevidence, &q.ConfidenceRationale,
			&q.EvidenceVersion, &q.ReportEvidenceVersion, &q.Report); err != nil {
			return out, err
		}
		if duplicateOf.Valid {
			id := duplicateOf.Int64
			q.DuplicateOf = &id
		}
		_ = json.Unmarshal([]byte(aidsJSON), &q.AssetIDs)
		out[nid] = q
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(out))
	byID := make(map[int64]int64, len(out))
	for nid, q := range out {
		ids = append(ids, q.ID)
		byID[q.ID] = nid
	}
	refs, err := d.findingRefsByIDs(ids)
	if err != nil {
		return out, err
	}
	for findingID, nid := range byID {
		q := out[nid]
		q.AssetRefs = refs[findingID]
		out[nid] = q
	}
	return out, nil
}
