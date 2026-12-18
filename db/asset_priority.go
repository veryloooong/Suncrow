package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type AssetEntryScoreInput struct {
	AssetID             int64
	EntryKind           string
	EntryKey            string
	PriorityScore       *float64
	PriorityBand        string
	Confidence          *float64
	ProfileCompleteness *float64
	ProfileStatus       string
	ScoreStatus         string
	Components          any
	Reasons             any
	MissingData         any
	ModelVersion        string
	ProfileModelVersion string
	EvidenceUpdatedAt   *time.Time
}

// UpsertAssetEntryScore stores the latest derived score for one external
// entry. The asset_refs row remains the ownership and authorization anchor.
func (s *AssetStore) UpsertAssetEntryScore(input AssetEntryScoreInput) (int64, error) {
	if s == nil || s.db == nil || input.AssetID <= 0 {
		return 0, fmt.Errorf("asset score store is unavailable")
	}
	components, err := json.Marshal(input.Components)
	if err != nil {
		return 0, err
	}
	reasons, err := json.Marshal(input.Reasons)
	if err != nil {
		return 0, err
	}
	missing, err := json.Marshal(input.MissingData)
	if err != nil {
		return 0, err
	}
	snapshot, err := json.Marshal(map[string]any{
		"priority_score": input.PriorityScore, "priority_band": input.PriorityBand,
		"confidence": input.Confidence, "profile_completeness": input.ProfileCompleteness,
		"profile_status": input.ProfileStatus, "score_status": input.ScoreStatus,
		"components": json.RawMessage(components), "reasons": json.RawMessage(reasons),
		"missing_data": json.RawMessage(missing), "model_version": input.ModelVersion,
		"profile_model_version": input.ProfileModelVersion,
		"evidence_updated_at":   input.EvidenceUpdatedAt,
	})
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var scoreID int64
	err = tx.QueryRow(`
INSERT INTO asset_entry_scores(
    asset_ref_id, entry_kind, entry_key, priority_score, priority_band,
    confidence, profile_completeness, profile_status, score_status,
    components_json, reasons_json, missing_data_json, model_version,
    profile_model_version, evidence_updated_at, scored_at
)
SELECT r.id, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11::jsonb,
       $12::jsonb, $13, $14, $15, now()
FROM asset_refs r
WHERE r.plane='external' AND r.local_id=$1
ON CONFLICT (asset_ref_id, entry_kind, entry_key) DO UPDATE SET
    priority_score=EXCLUDED.priority_score,
    priority_band=EXCLUDED.priority_band,
    confidence=EXCLUDED.confidence,
    profile_completeness=EXCLUDED.profile_completeness,
    profile_status=EXCLUDED.profile_status,
    score_status=EXCLUDED.score_status,
    components_json=EXCLUDED.components_json,
    reasons_json=EXCLUDED.reasons_json,
    missing_data_json=EXCLUDED.missing_data_json,
    model_version=EXCLUDED.model_version,
    profile_model_version=EXCLUDED.profile_model_version,
    evidence_updated_at=EXCLUDED.evidence_updated_at,
    scored_at=now()
RETURNING score_id`, input.AssetID, input.EntryKind, input.EntryKey, input.PriorityScore,
		input.PriorityBand, input.Confidence, input.ProfileCompleteness, input.ProfileStatus,
		input.ScoreStatus, components, reasons, missing, input.ModelVersion,
		input.ProfileModelVersion, input.EvidenceUpdatedAt).Scan(&scoreID)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("external asset reference missing for asset %d", input.AssetID)
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`
INSERT INTO asset_entry_score_history(score_id, asset_ref_id, entry_kind, entry_key, snapshot_json)
SELECT score_id, asset_ref_id, entry_kind, entry_key, $2::jsonb
FROM asset_entry_scores WHERE score_id=$1`, scoreID, snapshot); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return scoreID, nil
}

// AssetPriorityFinding is the minimal finding evidence used by the
// deterministic entry-priority preview. Evidence text is intentionally left
// out; the caller can explain a score by finding ID and disposition.
type AssetPriorityFinding struct {
	AssetID            int64     `json:"asset_id"`
	FindingID          int64     `json:"finding_id"`
	Name               string    `json:"name"`
	Severity           string    `json:"severity"`
	Status             string    `json:"status"`
	VerificationStatus string    `json:"verification_status"`
	POELevel           int       `json:"poe_level"`
	CreatedAt          time.Time `json:"created_at"`
}

type AssetPriorityScanCandidate struct {
	AssetID     int64     `json:"asset_id"`
	CandidateID int64     `json:"candidate_id"`
	AssetKey    string    `json:"asset_key"`
	Severity    string    `json:"severity"`
	State       string    `json:"state"`
	Category    string    `json:"category"`
	CreatedAt   time.Time `json:"created_at"`
}

type AssetPriorityRiskSignal struct {
	AssetID    int64     `json:"asset_id"`
	CVEID      string    `json:"cve_id"`
	Vendor     string    `json:"vendor,omitempty"`
	Product    string    `json:"product,omitempty"`
	Severity   string    `json:"severity"`
	CVSS       float64   `json:"cvss"`
	EPSS       float64   `json:"epss"`
	KEVAddedAt string    `json:"kev_added_at,omitempty"`
	CPEs       []string  `json:"cpes"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AssetPriorityRiskSignals returns pre-matched external intelligence for
// scoped assets. Callers still verify the product/version against the specific
// service entry before applying the signal.
func (s *AssetStore) AssetPriorityRiskSignals(assetIDs []int64) ([]AssetPriorityRiskSignal, error) {
	out := make([]AssetPriorityRiskSignal, 0)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT matched.asset_id, c.cve_id, COALESCE(c.vendor,''), COALESCE(c.product,''),
       lower(COALESCE(c.severity,'')), c.cvss, c.epss,
       COALESCE(c.kev_added_at::text,''), COALESCE(array_to_json(c.cpes)::text,'[]'), c.updated_at
FROM risk_intel_cves c
CROSS JOIN LATERAL unnest(c.matched_assets) AS matched(asset_id)
WHERE matched.asset_id=ANY($1::bigint[])
ORDER BY matched.asset_id, c.cve_id`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetPriorityRiskSignal
		var cpes []byte
		if err := rows.Scan(&item.AssetID, &item.CVEID, &item.Vendor, &item.Product,
			&item.Severity, &item.CVSS, &item.EPSS, &item.KEVAddedAt, &cpes, &item.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(cpes, &item.CPEs)
		if item.CPEs == nil {
			item.CPEs = []string{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AssetPriorityHTTPDetails loads the latest structured HTTP observations for a
// batch of already scope-checked assets.
func (s *AssetStore) AssetPriorityHTTPDetails(assetIDs []int64) (map[int64]AssetHTTPDetail, error) {
	out := make(map[int64]AssetHTTPDetail)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT asset_id, url, final_url, status_code, content_type, server,
       COALESCE(headers,'{}'::jsonb), COALESCE(redirect_chain,'[]'::jsonb),
       COALESCE(security_headers,'{}'::jsonb), COALESCE(tls,'{}'::jsonb),
       body_sha256, observed_at, source
FROM asset_http_details WHERE asset_id=ANY($1::bigint[])
ORDER BY asset_id`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetHTTPDetail
		var status sql.NullInt64
		var headers, redirects, security, tls []byte
		if err := rows.Scan(&item.AssetID, &item.URL, &item.FinalURL, &status,
			&item.ContentType, &item.Server, &headers, &redirects, &security, &tls,
			&item.BodySHA256, &item.ObservedAt, &item.Source); err != nil {
			return nil, err
		}
		if status.Valid {
			code := int(status.Int64)
			item.StatusCode = &code
		}
		item.Headers = map[string]string{}
		item.SecurityHeaders = map[string]string{}
		item.TLS = map[string]any{}
		item.RedirectChain = []AssetRedirect{}
		_ = json.Unmarshal(headers, &item.Headers)
		_ = json.Unmarshal(redirects, &item.RedirectChain)
		_ = json.Unmarshal(security, &item.SecurityHeaders)
		_ = json.Unmarshal(tls, &item.TLS)
		out[item.AssetID] = item
	}
	return out, rows.Err()
}

// AssetPriorityServices loads port-level observations for a batch of scoped
// assets. Each returned service is a separate priority entry.
func (s *AssetStore) AssetPriorityServices(assetIDs []int64) (map[int64][]AssetServiceDetail, error) {
	out := make(map[int64][]AssetServiceDetail)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT id, asset_id, ip, port, protocol, state, service_name, product, version,
       COALESCE(array_to_json(cpe)::text,'[]'), banner, os, COALESCE(extra,'{}'::jsonb),
       first_seen, last_seen
FROM asset_services WHERE asset_id=ANY($1::bigint[])
ORDER BY asset_id, port, protocol, id`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetServiceDetail
		var cpe, extra []byte
		if err := rows.Scan(&item.ID, &item.AssetID, &item.IP, &item.Port,
			&item.Protocol, &item.State, &item.ServiceName, &item.Product,
			&item.Version, &cpe, &item.Banner, &item.OS, &extra,
			&item.FirstSeen, &item.LastSeen); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(cpe, &item.CPE)
		_ = json.Unmarshal(extra, &item.Extra)
		if item.CPE == nil {
			item.CPE = []string{}
		}
		out[item.AssetID] = append(out[item.AssetID], item)
	}
	return out, rows.Err()
}

// AssetPriorityExplanation is a persisted score snapshot visible to a task
// only while its asset remains in that task's current approved scope.
type AssetPriorityExplanation struct {
	ScoreID             int64           `json:"score_id"`
	AssetID             int64           `json:"asset_id"`
	Label               string          `json:"label,omitempty"`
	AssetType           string          `json:"asset_type,omitempty"`
	EntryKind           string          `json:"entry_kind"`
	EntryKey            string          `json:"entry_key"`
	PriorityScore       *float64        `json:"priority_score"`
	PriorityBand        string          `json:"priority_band"`
	Confidence          *float64        `json:"confidence"`
	ProfileCompleteness *float64        `json:"profile_completeness"`
	ProfileStatus       string          `json:"profile_status"`
	ScoreStatus         string          `json:"score_status"`
	Components          json.RawMessage `json:"components"`
	Reasons             json.RawMessage `json:"reasons"`
	BusinessImpact      json.RawMessage `json:"business_impact"`
	MissingData         json.RawMessage `json:"missing_data"`
	ModelVersion        string          `json:"model_version"`
	ProfileModelVersion string          `json:"profile_model_version"`
	EvidenceUpdatedAt   *time.Time      `json:"evidence_updated_at"`
	ScoredAt            time.Time       `json:"scored_at"`
}

type AssetPriorityHistoryEntry struct {
	HistoryID     int64           `json:"history_id"`
	ScoreID       int64           `json:"score_id"`
	TriggerReason string          `json:"trigger_reason"`
	Snapshot      json.RawMessage `json:"snapshot"`
	CreatedAt     time.Time       `json:"created_at"`
}

type AssetPriorityBusinessImpact struct {
	AssetID   int64     `json:"asset_id,omitempty"`
	ScoreID   int64     `json:"score_id"`
	EntryKind string    `json:"entry_kind,omitempty"`
	EntryKey  string    `json:"entry_key,omitempty"`
	Rating    int       `json:"rating"`
	Rationale string    `json:"rationale"`
	ActorName string    `json:"actor_name"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AssetPriorityBusinessImpactHistoryEntry struct {
	HistoryID int64     `json:"history_id"`
	ScoreID   int64     `json:"score_id"`
	Rating    int       `json:"rating"`
	Rationale string    `json:"rationale"`
	ActorName string    `json:"actor_name"`
	CreatedAt time.Time `json:"created_at"`
}

type AssetPriorityDecision struct {
	DecisionID int64           `json:"decision_id"`
	ScoreID    int64           `json:"score_id"`
	Decision   string          `json:"decision"`
	Reason     string          `json:"reason"`
	ActionID   string          `json:"action_id,omitempty"`
	Snapshot   json.RawMessage `json:"snapshot"`
	CreatedAt  time.Time       `json:"created_at"`
}

// AssetPriorityBusinessImpacts loads the operator annotations for a batch of
// already scope-checked assets, keyed by their stable entry identity.
func (s *AssetStore) AssetPriorityBusinessImpacts(assetIDs []int64) (map[string]AssetPriorityBusinessImpact, error) {
	out := make(map[string]AssetPriorityBusinessImpact)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT ar.local_id, es.entry_kind, es.entry_key, bi.score_id, bi.rating,
       bi.rationale, bi.actor_name, bi.updated_at
FROM asset_entry_business_impact bi
JOIN asset_entry_scores es ON es.score_id=bi.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
WHERE ar.local_id=ANY($1::bigint[])`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetPriorityBusinessImpact
		if err := rows.Scan(&item.AssetID, &item.EntryKind, &item.EntryKey, &item.ScoreID,
			&item.Rating, &item.Rationale, &item.ActorName, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out[fmt.Sprintf("%d|%s|%s", item.AssetID, item.EntryKind, item.EntryKey)] = item
	}
	return out, rows.Err()
}

// GetAssetPriorityBusinessImpact returns a manually reviewed impact label only
// when its score entry still belongs to the task's current approved scope.
func (s *AssetStore) GetAssetPriorityBusinessImpact(taskID, scoreID int64) (*AssetPriorityBusinessImpact, error) {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 {
		return nil, fmt.Errorf("task and score are required")
	}
	var out AssetPriorityBusinessImpact
	err := s.db.QueryRow(`WITH `+scopeTargetCTE+`
SELECT bi.score_id, bi.rating, bi.rationale, bi.actor_name, bi.updated_at
FROM asset_entry_business_impact bi
JOIN asset_entry_scores es ON es.score_id=bi.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE es.score_id=$2`, taskID, scoreID).Scan(
		&out.ScoreID, &out.Rating, &out.Rationale, &out.ActorName, &out.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *AssetStore) ListAssetPriorityBusinessImpactHistory(taskID, scoreID int64, limit int) ([]AssetPriorityBusinessImpactHistoryEntry, error) {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 {
		return nil, fmt.Errorf("task and score are required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`WITH `+scopeTargetCTE+`
SELECT h.history_id, h.score_id, h.rating, h.rationale, h.actor_name, h.created_at
FROM asset_entry_business_impact_history h
JOIN asset_entry_scores es ON es.score_id=h.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE h.score_id=$2
ORDER BY h.created_at DESC, h.history_id DESC
LIMIT $3`, taskID, scoreID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPriorityBusinessImpactHistoryEntry, 0)
	for rows.Next() {
		var item AssetPriorityBusinessImpactHistoryEntry
		if err := rows.Scan(&item.HistoryID, &item.ScoreID, &item.Rating, &item.Rationale, &item.ActorName, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SetAssetPriorityBusinessImpact records an operator label and audit snapshot.
// The score entry's current task scope is checked inside the write transaction.
func (s *AssetStore) SetAssetPriorityBusinessImpact(taskID, scoreID int64, rating int, rationale string, actorUserID *int64, actorName string) (*AssetPriorityBusinessImpact, error) {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 || rating < 1 || rating > 5 {
		return nil, fmt.Errorf("task, score, and impact rating from 1 to 5 are required")
	}
	if len(rationale) > 2000 {
		return nil, fmt.Errorf("impact rationale must be 2000 characters or fewer")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var allowedScoreID int64
	err = tx.QueryRow(`WITH `+scopeTargetCTE+`
SELECT es.score_id
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE es.score_id=$2`, taskID, scoreID).Scan(&allowedScoreID)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("priority entry is not in the current task scope")
	}
	if err != nil {
		return nil, err
	}
	var actor any
	if actorUserID != nil && *actorUserID > 0 {
		actor = *actorUserID
	}
	var out AssetPriorityBusinessImpact
	err = tx.QueryRow(`
INSERT INTO asset_entry_business_impact(score_id, rating, rationale, actor_user_id, actor_name, updated_at)
VALUES($1,$2,$3,$4,$5,now())
ON CONFLICT(score_id) DO UPDATE SET rating=EXCLUDED.rating, rationale=EXCLUDED.rationale,
  actor_user_id=EXCLUDED.actor_user_id, actor_name=EXCLUDED.actor_name, updated_at=now()
RETURNING score_id, rating, rationale, actor_name, updated_at`, allowedScoreID, rating,
		strings.TrimSpace(rationale), actor, strings.TrimSpace(actorName)).Scan(
		&out.ScoreID, &out.Rating, &out.Rationale, &out.ActorName, &out.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO asset_entry_business_impact_history(score_id,rating,rationale,actor_user_id,actor_name)
SELECT score_id,rating,rationale,actor_user_id,actor_name FROM asset_entry_business_impact WHERE score_id=$1`, allowedScoreID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE asset_entry_scores SET score_status='stale' WHERE score_id=$1`, allowedScoreID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetGlobalAssetPriorityBusinessImpact reads an operator annotation without a
// task context. The UI can update it from the company-scoped priority field.
func (s *AssetStore) GetGlobalAssetPriorityBusinessImpact(scoreID int64) (*AssetPriorityBusinessImpact, error) {
	if s == nil || s.db == nil || scoreID <= 0 {
		return nil, fmt.Errorf("score is required")
	}
	var out AssetPriorityBusinessImpact
	err := s.db.QueryRow(`
SELECT bi.score_id, bi.rating, bi.rationale, bi.actor_name, bi.updated_at
FROM asset_entry_business_impact bi
JOIN asset_entry_scores es ON es.score_id=bi.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
WHERE es.score_id=$1`, scoreID).Scan(
		&out.ScoreID, &out.Rating, &out.Rationale, &out.ActorName, &out.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *AssetStore) ListGlobalAssetPriorityBusinessImpactHistory(scoreID int64, limit int) ([]AssetPriorityBusinessImpactHistoryEntry, error) {
	if s == nil || s.db == nil || scoreID <= 0 {
		return nil, fmt.Errorf("score is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT h.history_id, h.score_id, h.rating, h.rationale, h.actor_name, h.created_at
FROM asset_entry_business_impact_history h
JOIN asset_entry_scores es ON es.score_id=h.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
WHERE h.score_id=$1
ORDER BY h.created_at DESC, h.history_id DESC
LIMIT $2`, scoreID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPriorityBusinessImpactHistoryEntry, 0)
	for rows.Next() {
		var item AssetPriorityBusinessImpactHistoryEntry
		if err := rows.Scan(&item.HistoryID, &item.ScoreID, &item.Rating, &item.Rationale, &item.ActorName, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SetGlobalAssetPriorityBusinessImpact records an annotation against the
// task-independent entry score and marks that score stale for recalculation.
func (s *AssetStore) SetGlobalAssetPriorityBusinessImpact(scoreID int64, rating int, rationale string, actorUserID *int64, actorName string) (*AssetPriorityBusinessImpact, error) {
	if s == nil || s.db == nil || scoreID <= 0 || rating < 1 || rating > 5 {
		return nil, fmt.Errorf("score and impact rating from 1 to 5 are required")
	}
	if len(rationale) > 2000 {
		return nil, fmt.Errorf("impact rationale must be 2000 characters or fewer")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var allowedScoreID int64
	err = tx.QueryRow(`
SELECT es.score_id
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
WHERE es.score_id=$1`, scoreID).Scan(&allowedScoreID)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("priority entry not found")
	}
	if err != nil {
		return nil, err
	}
	var actor any
	if actorUserID != nil && *actorUserID > 0 {
		actor = *actorUserID
	}
	var out AssetPriorityBusinessImpact
	err = tx.QueryRow(`
INSERT INTO asset_entry_business_impact(score_id, rating, rationale, actor_user_id, actor_name, updated_at)
VALUES($1,$2,$3,$4,$5,now())
ON CONFLICT(score_id) DO UPDATE SET rating=EXCLUDED.rating, rationale=EXCLUDED.rationale,
  actor_user_id=EXCLUDED.actor_user_id, actor_name=EXCLUDED.actor_name, updated_at=now()
RETURNING score_id, rating, rationale, actor_name, updated_at`, allowedScoreID, rating,
		strings.TrimSpace(rationale), actor, strings.TrimSpace(actorName)).Scan(
		&out.ScoreID, &out.Rating, &out.Rationale, &out.ActorName, &out.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO asset_entry_business_impact_history(score_id,rating,rationale,actor_user_id,actor_name)
SELECT score_id,rating,rationale,actor_user_id,actor_name FROM asset_entry_business_impact WHERE score_id=$1`, allowedScoreID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE asset_entry_scores SET score_status='stale' WHERE score_id=$1`, allowedScoreID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListGlobalAssetPriorityHistory returns append-only recalculation snapshots
// without requiring a task.
func (s *AssetStore) ListGlobalAssetPriorityHistory(scoreID int64, limit int) ([]AssetPriorityHistoryEntry, error) {
	if s == nil || s.db == nil || scoreID <= 0 {
		return nil, fmt.Errorf("score is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT h.history_id, h.score_id, h.trigger_reason, h.snapshot_json, h.created_at
FROM asset_entry_score_history h
JOIN asset_entry_scores es ON es.score_id=h.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
WHERE h.score_id=$1
ORDER BY h.created_at DESC, h.history_id DESC
LIMIT $2`, scoreID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPriorityHistoryEntry, 0)
	for rows.Next() {
		var item AssetPriorityHistoryEntry
		if err := rows.Scan(&item.HistoryID, &item.ScoreID, &item.TriggerReason,
			&item.Snapshot, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListAssetPriorityHistory applies the current task scope before returning any
// historic score snapshots.
func (s *AssetStore) ListAssetPriorityHistory(taskID, scoreID int64, limit int) ([]AssetPriorityHistoryEntry, error) {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 {
		return nil, fmt.Errorf("task and score are required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`WITH `+scopeTargetCTE+`
SELECT h.history_id, h.score_id, h.trigger_reason, h.snapshot_json, h.created_at
FROM asset_entry_score_history h
JOIN asset_entry_scores es ON es.score_id=h.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE h.score_id=$2
ORDER BY h.created_at DESC, h.history_id DESC
LIMIT $3`, taskID, scoreID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPriorityHistoryEntry, 0)
	for rows.Next() {
		var item AssetPriorityHistoryEntry
		if err := rows.Scan(&item.HistoryID, &item.ScoreID, &item.TriggerReason,
			&item.Snapshot, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListAssetPriorityExplanations returns score snapshots for assets that are
// still in the task's current approved scope. The task filter is applied in
// SQL before any score or explanation data is returned.
func (s *AssetStore) ListAssetPriorityExplanations(taskID int64, limit, offset int) ([]AssetPriorityExplanation, int, error) {
	if s == nil || s.db == nil || taskID <= 0 {
		return nil, 0, fmt.Errorf("task and asset store are required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.db.QueryRow(`WITH `+scopeTargetCTE+`
SELECT count(*) FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id`, taskID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`WITH `+scopeTargetCTE+`
SELECT es.score_id, a.id, COALESCE(NULLIF(a.domain,''), NULLIF(a.ip,''), a.app_name, a.root_domain, ''),
       a.type, es.entry_kind, es.entry_key, es.priority_score,
       es.priority_band, es.confidence, es.profile_completeness,
       CASE WHEN es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.profile_status END,
       CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.score_status END,
       es.components_json, es.reasons_json,
       es.missing_data_json, es.model_version, es.profile_model_version,
       es.evidence_updated_at, es.scored_at,
       CASE WHEN bi.score_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
           'score_id',bi.score_id,'rating',bi.rating,'rationale',bi.rationale,
           'actor_name',bi.actor_name,'updated_at',bi.updated_at) END
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
LEFT JOIN asset_entry_business_impact bi ON bi.score_id=es.score_id
ORDER BY (es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at >= now() - interval '30 days') DESC,
         es.priority_score DESC NULLS LAST, es.scored_at DESC, es.score_id
LIMIT $2 OFFSET $3`, taskID, limit, offset)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]AssetPriorityExplanation, 0)
	for rows.Next() {
		var item AssetPriorityExplanation
		if err := rows.Scan(&item.ScoreID, &item.AssetID, &item.Label, &item.AssetType,
			&item.EntryKind, &item.EntryKey, &item.PriorityScore, &item.PriorityBand,
			&item.Confidence, &item.ProfileCompleteness, &item.ProfileStatus,
			&item.ScoreStatus, &item.Components, &item.Reasons, &item.MissingData,
			&item.ModelVersion, &item.ProfileModelVersion, &item.EvidenceUpdatedAt,
			&item.ScoredAt, &item.BusinessImpact); err != nil {
			return nil, total, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func priorityCompanyScope(companyID *int64, unassigned bool) (any, bool) {
	if unassigned {
		return nil, true
	}
	if companyID != nil && *companyID > 0 {
		return *companyID, false
	}
	return nil, false
}

// ListGlobalAssetPriorityExplanations returns the task-independent priority
// snapshots for the selected company inventory. Empty companyID means all
// external assets; unassigned restricts the result to assets without a company.
func (s *AssetStore) ListGlobalAssetPriorityExplanations(companyID *int64, unassigned bool, limit, offset int) ([]AssetPriorityExplanation, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, fmt.Errorf("asset store is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	companyArg, unassignedOnly := priorityCompanyScope(companyID, unassigned)
	var total int
	if err := s.db.QueryRow(`
SELECT count(*)
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
WHERE ($1::bigint IS NULL OR a.company_id=$1::bigint)
  AND (NOT $2::boolean OR a.company_id IS NULL)`, companyArg, unassignedOnly).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`
SELECT es.score_id, a.id, COALESCE(NULLIF(a.domain,''), NULLIF(a.ip,''), a.app_name, a.root_domain, ''),
       a.type, es.entry_kind, es.entry_key, es.priority_score,
       es.priority_band, es.confidence, es.profile_completeness,
       CASE WHEN es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.profile_status END,
       CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.score_status END,
       es.components_json, es.reasons_json,
       es.missing_data_json, es.model_version, es.profile_model_version,
       es.evidence_updated_at, es.scored_at,
       CASE WHEN bi.score_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
           'score_id',bi.score_id,'rating',bi.rating,'rationale',bi.rationale,
           'actor_name',bi.actor_name,'updated_at',bi.updated_at) END
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
LEFT JOIN asset_entry_business_impact bi ON bi.score_id=es.score_id
WHERE ($1::bigint IS NULL OR a.company_id=$1::bigint)
  AND (NOT $2::boolean OR a.company_id IS NULL)
ORDER BY (es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at >= now() - interval '30 days') DESC,
         es.priority_score DESC NULLS LAST, es.scored_at DESC, es.score_id
LIMIT $3 OFFSET $4`, companyArg, unassignedOnly, limit, offset)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]AssetPriorityExplanation, 0)
	for rows.Next() {
		var item AssetPriorityExplanation
		if err := rows.Scan(&item.ScoreID, &item.AssetID, &item.Label, &item.AssetType,
			&item.EntryKind, &item.EntryKey, &item.PriorityScore, &item.PriorityBand,
			&item.Confidence, &item.ProfileCompleteness, &item.ProfileStatus,
			&item.ScoreStatus, &item.Components, &item.Reasons, &item.MissingData,
			&item.ModelVersion, &item.ProfileModelVersion, &item.EvidenceUpdatedAt,
			&item.ScoredAt, &item.BusinessImpact); err != nil {
			return nil, total, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// ListGlobalAssetPriorityExplanationsForAsset returns every persisted
// task-independent entry score for one external asset. It powers the compact
// priority section in the asset detail sheet.
func (s *AssetStore) ListGlobalAssetPriorityExplanationsForAsset(assetID int64) ([]AssetPriorityExplanation, error) {
	if s == nil || s.db == nil || assetID <= 0 {
		return nil, fmt.Errorf("asset and asset store are required")
	}
	rows, err := s.db.Query(`
SELECT es.score_id, a.id, COALESCE(NULLIF(a.domain,''), NULLIF(a.ip,''), a.app_name, a.root_domain, ''),
       a.type, es.entry_kind, es.entry_key, es.priority_score,
       es.priority_band, es.confidence, es.profile_completeness,
       CASE WHEN es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.profile_status END,
       CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.score_status END,
       es.components_json, es.reasons_json,
       es.missing_data_json, es.model_version, es.profile_model_version,
       es.evidence_updated_at, es.scored_at,
       CASE WHEN bi.score_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
           'score_id',bi.score_id,'rating',bi.rating,'rationale',bi.rationale,
           'actor_name',bi.actor_name,'updated_at',bi.updated_at) END
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
LEFT JOIN asset_entry_business_impact bi ON bi.score_id=es.score_id
WHERE a.id=$1
ORDER BY (es.priority_score IS NULL), es.priority_score DESC NULLS LAST,
         es.scored_at DESC, es.score_id`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPriorityExplanation, 0)
	for rows.Next() {
		var item AssetPriorityExplanation
		if err := rows.Scan(&item.ScoreID, &item.AssetID, &item.Label, &item.AssetType,
			&item.EntryKind, &item.EntryKey, &item.PriorityScore, &item.PriorityBand,
			&item.Confidence, &item.ProfileCompleteness, &item.ProfileStatus,
			&item.ScoreStatus, &item.Components, &item.Reasons, &item.MissingData,
			&item.ModelVersion, &item.ProfileModelVersion, &item.EvidenceUpdatedAt,
			&item.ScoredAt, &item.BusinessImpact); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AttachAssetPriorities adds the compact priority field to asset inventory
// rows without making asset listing depend on a task. Each asset exposes its
// highest scored entry; an asset with no stored scores keeps Priority nil.
func (s *AssetStore) AttachAssetPriorities(assets []*Asset) error {
	if s == nil || s.db == nil || len(assets) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(assets))
	byID := make(map[int64]*Asset, len(assets))
	for _, asset := range assets {
		if asset == nil || asset.ID <= 0 {
			continue
		}
		ids = append(ids, asset.ID)
		byID[asset.ID] = asset
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.db.Query(`
SELECT ar.local_id, es.score_id, es.entry_kind, es.entry_key,
       es.priority_score, es.priority_band,
       CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.score_status END,
       es.profile_completeness, es.scored_at, es.evidence_updated_at
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
WHERE ar.local_id = ANY($1::bigint[])
ORDER BY ar.local_id,
         (es.priority_score IS NULL),
         es.priority_score DESC NULLS LAST,
         (CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
                THEN 'stale' ELSE es.score_status END = 'stale'),
         es.scored_at DESC, es.score_id DESC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	counts := make(map[int64]int, len(ids))
	for rows.Next() {
		var assetID int64
		var summary AssetPrioritySummary
		var scoredAt sql.NullTime
		var evidenceUpdatedAt sql.NullTime
		if err := rows.Scan(&assetID, &summary.ScoreID, &summary.EntryKind, &summary.EntryKey,
			&summary.PriorityScore, &summary.PriorityBand, &summary.ScoreStatus,
			&summary.ProfileCompleteness, &scoredAt, &evidenceUpdatedAt); err != nil {
			return err
		}
		counts[assetID]++
		asset := byID[assetID]
		if asset == nil || asset.Priority != nil {
			continue
		}
		if scoredAt.Valid {
			value := scoredAt.Time
			summary.ScoredAt = &value
		}
		if evidenceUpdatedAt.Valid {
			value := evidenceUpdatedAt.Time
			summary.EvidenceUpdatedAt = &value
		}
		asset.Priority = &summary
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for assetID, count := range counts {
		if asset := byID[assetID]; asset != nil && asset.Priority != nil {
			asset.Priority.EntryCount = count
		}
	}
	return nil
}

// GetAssetPriorityExplanation rechecks current task scope on every read. A
// score ID alone never grants access to the associated asset or evidence.
func (s *AssetStore) GetAssetPriorityExplanation(taskID, scoreID int64) (*AssetPriorityExplanation, error) {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 {
		return nil, fmt.Errorf("task and score are required")
	}
	var out AssetPriorityExplanation
	err := s.db.QueryRow(`WITH `+scopeTargetCTE+`
SELECT es.score_id, a.id, es.entry_kind, es.entry_key, es.priority_score,
       es.priority_band, es.confidence, es.profile_completeness,
       CASE WHEN es.evidence_updated_at IS NOT NULL AND es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.profile_status END,
       CASE WHEN es.evidence_updated_at IS NULL OR es.evidence_updated_at < now() - interval '30 days'
            THEN 'stale' ELSE es.score_status END,
       es.components_json, es.reasons_json,
       es.missing_data_json, es.model_version, es.profile_model_version,
       es.evidence_updated_at, es.scored_at,
       CASE WHEN bi.score_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
           'score_id',bi.score_id,'rating',bi.rating,'rationale',bi.rationale,
           'actor_name',bi.actor_name,'updated_at',bi.updated_at) END
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
LEFT JOIN asset_entry_business_impact bi ON bi.score_id=es.score_id
WHERE es.score_id=$2`, taskID, scoreID).Scan(
		&out.ScoreID, &out.AssetID, &out.EntryKind, &out.EntryKey,
		&out.PriorityScore, &out.PriorityBand, &out.Confidence,
		&out.ProfileCompleteness, &out.ProfileStatus, &out.ScoreStatus,
		&out.Components, &out.Reasons, &out.MissingData, &out.ModelVersion,
		&out.ProfileModelVersion, &out.EvidenceUpdatedAt, &out.ScoredAt, &out.BusinessImpact,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RecordAssetPriorityDecision stores the score snapshot and Planner's choice
// while the score is still visible in the task's current approved scope.
func (s *AssetStore) RecordAssetPriorityDecision(taskID, scoreID int64, decision, reason, actionID string) error {
	if s == nil || s.db == nil || taskID <= 0 || scoreID <= 0 {
		return fmt.Errorf("task and score are required")
	}
	decision = strings.TrimSpace(strings.ToLower(decision))
	reason = strings.TrimSpace(reason)
	actionID = strings.TrimSpace(actionID)
	if decision != "selected" && decision != "skipped" && decision != "outside_queue" {
		return fmt.Errorf("decision must be selected, skipped, or outside_queue")
	}
	if reason == "" || len(reason) > 2000 || len(actionID) > 200 {
		return fmt.Errorf("reason must contain 1–2000 characters and action_id at most 200 characters")
	}
	result, err := s.db.Exec(`WITH `+scopeTargetCTE+`
INSERT INTO asset_priority_decisions(task_id, score_id, decision, reason, action_id, snapshot_json)
SELECT $1, es.score_id, $3, $4, NULLIF($5,''), jsonb_build_object(
  'priority_score',es.priority_score,'priority_band',es.priority_band,
  'score_status',es.score_status,'model_version',es.model_version,
  'scored_at',es.scored_at,'components',es.components_json,'reasons',es.reasons_json
)
FROM asset_entry_scores es
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE es.score_id=$2`, taskID, scoreID, decision, reason, actionID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("score is not in the current task scope")
	}
	return nil
}

// ListAssetPriorityDecisions returns audit rows only while their entries
// remain visible in the task's current approved scope.
func (s *AssetStore) ListAssetPriorityDecisions(taskID int64, limit int) ([]AssetPriorityDecision, error) {
	out := make([]AssetPriorityDecision, 0)
	if s == nil || s.db == nil || taskID <= 0 {
		return out, fmt.Errorf("task and asset store are required")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`WITH `+scopeTargetCTE+`
SELECT d.decision_id,d.score_id,d.decision,d.reason,COALESCE(d.action_id,''),
       d.snapshot_json,d.created_at
FROM asset_priority_decisions d
JOIN asset_entry_scores es ON es.score_id=d.score_id
JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
JOIN assets a ON a.id=ar.local_id
JOIN target ON target.id=a.id
WHERE d.task_id=$1
ORDER BY d.created_at DESC,d.decision_id DESC
LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetPriorityDecision
		if err := rows.Scan(&item.DecisionID, &item.ScoreID, &item.Decision, &item.Reason,
			&item.ActionID, &item.Snapshot, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AssetPriorityScanCandidates returns active scanner candidates owned by the
// same company scope as the asset, matched only by exact host/IP/URL.
func (s *AssetStore) AssetPriorityScanCandidates(assetIDs []int64) ([]AssetPriorityScanCandidate, error) {
	out := make([]AssetPriorityScanCandidate, 0)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`WITH target_assets AS (
  SELECT a.id, a.domain, a.ip, a.url, a.company_id FROM assets a
  WHERE a.id=ANY($1::bigint[])
)
SELECT DISTINCT ta.id, c.id, c.asset_key, lower(COALESCE(c.severity,'')), lower(COALESCE(c.state,'')),
       lower(COALESCE(c.category,'')), c.created_at
FROM target_assets ta
JOIN scan_candidates c ON (
     lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(ta.domain,''),'/'))
  OR lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(ta.ip,''),'/'))
  OR lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(ta.url,''),'/'))
  OR lower(rtrim(c.asset_key,'/'))=lower(COALESCE(substring(ta.url from '^[A-Za-z]+://([^/:?#]+)'),''))
  OR EXISTS (
       SELECT 1 FROM asset_http_details http
       WHERE http.asset_id=ta.id AND (
           lower(rtrim(c.asset_key,'/'))=lower(rtrim(http.url,'/'))
           OR lower(rtrim(c.asset_key,'/'))=lower(rtrim(http.final_url,'/'))
       )
  )
  OR EXISTS (
       SELECT 1 FROM asset_services svc
       WHERE svc.asset_id=ta.id AND lower(rtrim(c.asset_key,'/'))=lower(
         CASE WHEN position(':' in COALESCE(NULLIF(svc.ip,''),NULLIF(ta.ip,''),ta.domain,''))>0
              THEN '['||COALESCE(NULLIF(svc.ip,''),NULLIF(ta.ip,''),ta.domain,'')||']:'
              ELSE COALESCE(NULLIF(svc.ip,''),NULLIF(ta.ip,''),ta.domain,'')||':' END||svc.port||'/'||svc.protocol
       )
  )
)
JOIN scan_jobs j ON j.id=c.job_id AND j.company_id IS NOT DISTINCT FROM ta.company_id
WHERE c.duplicate_of IS NULL AND c.state IN ('new','triaged','verifying','confirmed')
ORDER BY ta.id, c.id`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetPriorityScanCandidate
		if err := rows.Scan(&item.AssetID, &item.CandidateID, &item.AssetKey, &item.Severity, &item.State,
			&item.Category, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListAssetPriorityCandidates returns assets in the task's operator-approved
// scope that are either not yet covered, have an active finding needing review,
// or carry a stale derived priority score that must be refreshed.
func (s *AssetStore) ListAssetPriorityCandidates(taskID int64, limit, offset int) ([]CoverageAsset, int, error) {
	if taskID <= 0 {
		return nil, 0, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	base := `WITH ` + scopeTargetCTE + `,
context_explorations AS (
  SELECT t.exploration_id FROM tasks t JOIN context_tasks ctx ON ctx.task_id=t.id
),
rotation_targets AS (
  SELECT DISTINCT a.id
  FROM assets a JOIN target ON target.id=a.id
  WHERE EXISTS (
    SELECT 1 FROM exploration_anchors ea
    JOIN exploration_nodes en ON en.id=ea.node_id AND en.kind='fact'
    JOIN context_explorations ce ON ce.exploration_id=en.exploration_id
    WHERE ea.asset_id=a.id
  )
    AND mod((hashtextextended(a.id::text || to_char(date_trunc('month',now()),'YYYY-MM'),0) & 2147483647),20)=0
    AND NOT EXISTS (
      SELECT 1 FROM asset_priority_decisions d
      JOIN asset_entry_scores es ON es.score_id=d.score_id
      JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
      WHERE d.task_id=$1 AND ar.local_id=a.id AND d.created_at >= now() - interval '30 days'
    )
    AND (
      NOT EXISTS (
        SELECT 1 FROM asset_entry_scores es
        JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
        WHERE ar.local_id=a.id AND es.entry_kind='asset' AND es.entry_key='self'
      ) OR EXISTS (
        SELECT 1 FROM asset_entry_scores es
        JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
        WHERE ar.local_id=a.id AND es.entry_kind='asset' AND es.entry_key='self'
          AND es.scored_at < now() - interval '30 days'
      )
    )
),
priority_targets AS (
  SELECT DISTINCT a.id, a.type,
         COALESCE(a.url, a.domain, a.ip, a.app_name, a.root_domain, '') AS label,
         a.last_seen
  FROM assets a JOIN target ON target.id=a.id
  WHERE NOT EXISTS (
    SELECT 1 FROM exploration_anchors ea
    JOIN exploration_nodes en ON en.id=ea.node_id AND en.kind='fact'
    JOIN context_explorations ce ON ce.exploration_id=en.exploration_id
    WHERE ea.asset_id=a.id
  ) OR EXISTS (
    SELECT 1 FROM findings f
    WHERE (lower(COALESCE(f.status,''))='confirmed'
           OR lower(COALESCE(f.verification_status,''))='verified' OR f.poe_level >= 3)
      AND lower(COALESCE(f.status,'')) NOT IN
          ('resolved','fixed','false_positive','ignored','duplicate','risk_accepted')
      AND (f.asset_ids @> jsonb_build_array(a.id) OR EXISTS (
        SELECT 1 FROM asset_refs ar
        JOIN finding_asset_refs far ON far.asset_ref_id=ar.id
        WHERE ar.plane='external' AND ar.local_id=a.id AND far.finding_id=f.id
      ))
  ) OR EXISTS (
    SELECT 1 FROM scan_candidates c
    JOIN scan_jobs j ON j.id=c.job_id AND j.company_id IS NOT DISTINCT FROM a.company_id
    WHERE c.duplicate_of IS NULL AND c.state IN ('new','triaged','verifying','confirmed')
      AND (
           lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(a.domain,''),'/'))
        OR lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(a.ip,''),'/'))
        OR lower(rtrim(c.asset_key,'/'))=lower(rtrim(COALESCE(a.url,''),'/'))
        OR lower(rtrim(c.asset_key,'/'))=lower(COALESCE(substring(a.url from '^[A-Za-z]+://([^/:?#]+)'),''))
      )
  ) OR EXISTS (
    SELECT 1 FROM asset_entry_scores es
    JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
    WHERE ar.local_id=a.id AND es.score_status IN ('stale','recompute_pending','error')
  ) OR EXISTS (SELECT 1 FROM rotation_targets rt WHERE rt.id=a.id)
),
eligible AS (
  SELECT p.*,
         EXISTS (
           SELECT 1 FROM asset_entry_scores es
           JOIN asset_refs ar ON ar.id=es.asset_ref_id AND ar.plane='external'
           WHERE ar.local_id=p.id AND es.score_status IN ('stale','recompute_pending','error')
         ) AS needs_refresh,
         EXISTS (SELECT 1 FROM rotation_targets rt WHERE rt.id=p.id) AS needs_rotation
  FROM priority_targets p
)`
	var total int
	if err := s.db.QueryRow(base+` SELECT count(*) FROM eligible`, taskID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(base+`
SELECT id, type, label, needs_refresh, needs_rotation FROM eligible
ORDER BY last_seen DESC NULLS LAST, id
LIMIT $2 OFFSET $3`, taskID, limit, offset)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]CoverageAsset, 0)
	for rows.Next() {
		var item CoverageAsset
		if err := rows.Scan(&item.ID, &item.Type, &item.Label, &item.NeedsRefresh, &item.NeedsRotation); err != nil {
			return nil, total, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// ListGlobalAssetPriorityInventory returns external assets in the selected
// company inventory (or all/unassigned when requested), independent of tasks.
// The caller evaluates each batch from stored evidence and upserts the
// task-independent score rows.
func (s *AssetStore) ListGlobalAssetPriorityInventory(companyID *int64, unassigned bool, limit, offset int) ([]CoverageAsset, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, fmt.Errorf("asset store is required")
	}
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	companyArg, unassignedOnly := priorityCompanyScope(companyID, unassigned)
	const where = `
FROM assets a
JOIN asset_refs ar ON ar.plane='external' AND ar.local_id=a.id
WHERE ($1::bigint IS NULL OR a.company_id=$1::bigint)
  AND (NOT $2::boolean OR a.company_id IS NULL)`
	var total int
	if err := s.db.QueryRow(`SELECT count(DISTINCT a.id)`+where, companyArg, unassignedOnly).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`
SELECT DISTINCT a.id, a.type,
       COALESCE(NULLIF(a.url,''), NULLIF(a.domain,''), NULLIF(a.ip,''), NULLIF(a.app_name,''), NULLIF(a.root_domain,''), ''),
       false, false`+where+`
ORDER BY a.id
LIMIT $3 OFFSET $4`, companyArg, unassignedOnly, limit, offset)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]CoverageAsset, 0)
	for rows.Next() {
		var item CoverageAsset
		if err := rows.Scan(&item.ID, &item.Type, &item.Label, &item.NeedsRefresh, &item.NeedsRotation); err != nil {
			return nil, total, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// GetGlobalAssetPriorityInventoryAsset returns the external inventory item for
// one asset so a single asset can be recalculated without scanning a whole
// company.
func (s *AssetStore) GetGlobalAssetPriorityInventoryAsset(assetID int64) (*CoverageAsset, error) {
	if s == nil || s.db == nil || assetID <= 0 {
		return nil, nil
	}
	var item CoverageAsset
	err := s.db.QueryRow(`
SELECT a.id, a.type,
       COALESCE(NULLIF(a.url,''), NULLIF(a.domain,''), NULLIF(a.ip,''), NULLIF(a.app_name,''), NULLIF(a.root_domain,''), ''),
       false, false
FROM assets a
JOIN asset_refs ar ON ar.plane='external' AND ar.local_id=a.id
WHERE a.id=$1
LIMIT 1`, assetID).Scan(&item.ID, &item.Type, &item.Label, &item.NeedsRefresh, &item.NeedsRotation)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// AssetPriorityFindings returns non-dismissed findings linked to the given
// external assets through either the legacy asset_ids field or asset_refs.
func (s *AssetStore) AssetPriorityFindings(assetIDs []int64) ([]AssetPriorityFinding, error) {
	out := make([]AssetPriorityFinding, 0)
	if s == nil || s.db == nil || len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
WITH target_assets AS (
  SELECT unnest($1::bigint[]) AS asset_id
)
SELECT DISTINCT ta.asset_id, f.id,
       COALESCE(NULLIF(f.name, ''), NULLIF(f.vulnclass, ''), 'Finding'),
       lower(COALESCE(f.severity, '')), lower(COALESCE(f.status, '')),
       lower(COALESCE(f.verification_status, 'unverified')), f.poe_level, f.created_at
FROM target_assets ta
JOIN findings f ON (
     f.asset_ids @> jsonb_build_array(ta.asset_id)
     OR EXISTS (
       SELECT 1 FROM asset_refs ar
       JOIN finding_asset_refs far ON far.asset_ref_id=ar.id
       WHERE ar.plane='external' AND ar.local_id=ta.asset_id AND far.finding_id=f.id
     )
)
WHERE lower(COALESCE(f.status, '')) NOT IN
      ('resolved','fixed','false_positive','ignored','duplicate','risk_accepted')
ORDER BY ta.asset_id, f.id`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetPriorityFinding
		if err := rows.Scan(&item.AssetID, &item.FindingID, &item.Name, &item.Severity,
			&item.Status, &item.VerificationStatus, &item.POELevel, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
