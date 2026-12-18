package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Asset discovery channels. "scan" is a native ScanJob observation, "agent" is
// an AI task/tool observation, and the remaining kinds are external or manual
// imports. Keep these values aligned with the migration CHECK constraints.
const (
	AssetSourceManual      = "manual"
	AssetSourceScan        = "scan"
	AssetSourceAgent       = "agent"
	AssetSourceTraffic     = "traffic"
	AssetSourceFOFA        = "fofa"
	AssetSourceHunter      = "hunter"
	AssetSourceAppStore    = "appstore"
	AssetSourceICP         = "icp"
	AssetSourceScopeSentry = "scopesentry"
	AssetSourceCT          = "ct"
	AssetSourcePassiveDNS  = "passive_dns"
	AssetSourceImport      = "import"
	AssetSourceSystem      = "system"
	AssetSourceLegacy      = "legacy"
	AssetSourceCollector   = "collector"
)

var assetSourcePriorities = map[string]int{
	AssetSourceManual:      100,
	AssetSourceScan:        80,
	AssetSourceTraffic:     70,
	AssetSourceAgent:       60,
	AssetSourceFOFA:        40,
	AssetSourceHunter:      38,
	AssetSourceAppStore:    36,
	AssetSourceICP:         34,
	AssetSourceScopeSentry: 35,
	AssetSourceImport:      30,
	AssetSourceCT:          25,
	AssetSourcePassiveDNS:  24,
	AssetSourceSystem:      20,
	AssetSourceLegacy:      0,
	AssetSourceCollector:   45,
}

// AssetProvenanceInput is one observation channel for an asset. SourceRef is a
// stable, human-readable reference such as task:12, scan_job:34 or
// scopesentry:project:acme. Engine is the concrete scanner (subfinder, httpx,
// nuclei, ...) and is intentionally separate from the channel.
type AssetProvenanceInput struct {
	SourceKind       string
	SourceRef        string
	Engine           string
	ExternalID       string
	SourceObservedAt *time.Time
	Confidence       string
	Metadata         map[string]any
}

// AssetProvenance is one append-only source record returned to the UI.
type AssetProvenance struct {
	ID               int64          `json:"id"`
	AssetID          int64          `json:"asset_id"`
	SourceKind       string         `json:"source_kind"`
	SourceRef        string         `json:"source_ref,omitempty"`
	Engine           string         `json:"engine,omitempty"`
	ExternalID       string         `json:"external_id,omitempty"`
	SourceObservedAt string         `json:"source_observed_at,omitempty"`
	RetrievedAt      string         `json:"retrieved_at"`
	Confidence       string         `json:"confidence"`
	Metadata         map[string]any `json:"metadata,omitempty"`
}

// WithSource returns a shallow store clone whose asset writes carry the given
// provenance. Nested upserts (root domain / subdomain / IP side effects) inherit
// it because they run through the same store.
func (s *AssetStore) WithSource(in AssetProvenanceInput) *AssetStore {
	next := *s
	next.source = &in
	return &next
}

func normalizeSourceKind(kind string) (string, int, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = AssetSourceLegacy
	}
	priority, ok := assetSourcePriorities[kind]
	if !ok {
		return "", 0, fmt.Errorf("invalid asset source kind %q", kind)
	}
	return kind, priority, nil
}

func (s *AssetStore) provenanceFor(taskID int64) AssetProvenanceInput {
	if s.source != nil {
		in := *s.source
		if strings.TrimSpace(in.SourceKind) == "" {
			in.SourceKind = AssetSourceImport
		}
		return in
	}
	if taskID > 0 {
		return AssetProvenanceInput{
			SourceKind: AssetSourceAgent,
			SourceRef:  fmt.Sprintf("task:%d", taskID),
		}
	}
	return AssetProvenanceInput{SourceKind: AssetSourceLegacy}
}

func (s *AssetStore) recordDefaultProvenance(assetID, taskID int64) error {
	return s.RecordAssetProvenance(assetID, s.provenanceFor(taskID))
}

// provenancePriority returns the numeric rank of the store's configured source
// for writes that need to compare itself with assets.primary_source_kind.
func (s *AssetStore) provenancePriority(taskID int64) int {
	_, priority, err := normalizeSourceKind(s.provenanceFor(taskID).SourceKind)
	if err != nil {
		return 0
	}
	return priority
}

// bumpsLastSeen reports whether this write is a direct observation. External
// indexes (FOFA / ScopeSentry) and bulk imports may enrich an asset, but their
// retrieval time must not make the asset look freshly observed by Suncrow.
func (s *AssetStore) bumpsLastSeen(taskID int64) bool {
	kind, _, err := normalizeSourceKind(s.provenanceFor(taskID).SourceKind)
	if err != nil {
		return true
	}
	switch kind {
	case AssetSourceFOFA, AssetSourceHunter, AssetSourceAppStore, AssetSourceICP,
		AssetSourceScopeSentry, AssetSourceCT, AssetSourcePassiveDNS, AssetSourceImport:
		return false
	default:
		return true
	}
}

type assetExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func (s *AssetStore) execer() assetExecer {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

// RecordAssetProvenance appends (or refreshes) one source observation and keeps
// the denormalised primary source on assets in sync. A source observed only in
// FOFA must not update assets.last_seen; callers own that field.
func (s *AssetStore) RecordAssetProvenance(assetID int64, in AssetProvenanceInput) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	kind, _, err := normalizeSourceKind(in.SourceKind)
	if err != nil {
		return err
	}
	sourceRef := strings.TrimSpace(in.SourceRef)
	if len(sourceRef) > 256 {
		sourceRef = sourceRef[:256]
	}
	engine := strings.TrimSpace(in.Engine)
	if len(engine) > 64 {
		engine = engine[:64]
	}
	externalID := strings.TrimSpace(in.ExternalID)
	if len(externalID) > 256 {
		externalID = externalID[:256]
	}
	confidence := strings.TrimSpace(in.Confidence)
	if confidence == "" {
		confidence = "observed"
	}
	metadata := in.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	rawMetadata, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal provenance metadata: %w", err)
	}

	exec := s.execer()
	if _, err := exec.Exec(`
INSERT INTO asset_provenance(
    asset_id, source_kind, source_ref, engine, external_id,
    source_observed_at, confidence, metadata
)
VALUES ($1, $2, $3, $4, $5, $6::timestamptz, $7, $8::jsonb)
ON CONFLICT (asset_id, source_kind, source_ref, engine, external_id) DO UPDATE SET
    source_observed_at = COALESCE(EXCLUDED.source_observed_at, asset_provenance.source_observed_at),
    retrieved_at       = now(),
    confidence         = EXCLUDED.confidence,
    metadata           = asset_provenance.metadata || EXCLUDED.metadata`,
		assetID, kind, sourceRef, engine, externalID,
		in.SourceObservedAt, confidence, string(rawMetadata),
	); err != nil {
		return fmt.Errorf("insert asset provenance: %w", err)
	}

	res, err := exec.Exec(`
UPDATE assets a
   SET primary_source_kind = CASE
           WHEN asset_source_priority($2) >= asset_source_priority(a.primary_source_kind)
           THEN $3 ELSE a.primary_source_kind END,
       primary_source_ref = CASE
           WHEN asset_source_priority($2) >= asset_source_priority(a.primary_source_kind)
           THEN $4 ELSE a.primary_source_ref END,
       source_count = GREATEST(
           1,
           (SELECT count(DISTINCT p.source_kind) FROM asset_provenance p WHERE p.asset_id = a.id)
       )
 WHERE a.id = $1`, assetID, kind, kind, sourceRef)
	if err != nil {
		return fmt.Errorf("update asset primary source: %w", err)
	}
	affected, err := res.RowsAffected()
	if err == nil && affected == 0 {
		return fmt.Errorf("asset %d not found", assetID)
	}
	return nil
}

// ListAssetProvenance returns the source timeline for the asset detail drawer.
func (s *AssetStore) ListAssetProvenance(assetID int64) ([]AssetProvenance, error) {
	rows, err := s.db.Query(`
SELECT id, asset_id, source_kind, source_ref, engine, external_id,
       COALESCE(source_observed_at::text, ''), retrieved_at::text,
       confidence, metadata
FROM asset_provenance
WHERE asset_id = $1
ORDER BY retrieved_at DESC, id DESC`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AssetProvenance{}
	for rows.Next() {
		var item AssetProvenance
		var rawMetadata []byte
		if err := rows.Scan(
			&item.ID, &item.AssetID, &item.SourceKind, &item.SourceRef,
			&item.Engine, &item.ExternalID, &item.SourceObservedAt,
			&item.RetrievedAt, &item.Confidence, &rawMetadata,
		); err != nil {
			return nil, err
		}
		if len(rawMetadata) > 0 {
			_ = json.Unmarshal(rawMetadata, &item.Metadata)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
