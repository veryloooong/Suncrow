package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

type networkScopeRecord struct {
	ID           int64
	OwnerScopeID int64
	ScopeKey     string
	Name         string
	ScopeKind    string
	CIDRs        []string
	Labels       map[string]any
	Provisional  bool
	Status       string
	SourceKind   string
	SourceRef    string
	FirstSeen    time.Time
	LastSeen     time.Time
}

type networkScopeReassignChange struct {
	SourceScopeID      int64    `json:"source_scope_id"`
	TargetScopeID      int64    `json:"target_scope_id"`
	SourceOwnerScopeID int64    `json:"source_owner_scope_id"`
	TargetOwnerScopeID int64    `json:"target_owner_scope_id"`
	Name               string   `json:"name"`
	CIDRs              []string `json:"cidrs"`
	Outcome            string   `json:"outcome"`
	MovedHosts         int      `json:"moved_hosts"`
}

type networkScopeRowScanner interface {
	Scan(dest ...any) error
}

func scanNetworkScopeRecord(row networkScopeRowScanner) (*networkScopeRecord, error) {
	var (
		scope     networkScopeRecord
		cidrsRaw  string
		labelsRaw []byte
	)
	if err := row.Scan(
		&scope.ID,
		&scope.OwnerScopeID,
		&scope.ScopeKey,
		&scope.Name,
		&scope.ScopeKind,
		&cidrsRaw,
		&labelsRaw,
		&scope.Provisional,
		&scope.Status,
		&scope.SourceKind,
		&scope.SourceRef,
		&scope.FirstSeen,
		&scope.LastSeen,
	); err != nil {
		return nil, err
	}
	scope.CIDRs = decodeJSONStringArray(cidrsRaw)
	if scope.CIDRs == nil {
		scope.CIDRs = []string{}
	}
	scope.Labels = map[string]any{}
	if len(labelsRaw) > 0 {
		_ = json.Unmarshal(labelsRaw, &scope.Labels)
	}
	return &scope, nil
}

const networkScopeRecordColumns = `id, owner_scope_id, scope_key, name, scope_kind,
	COALESCE(array_to_json(cidrs)::text, '[]'), labels, provisional, status,
	source_kind, source_ref, first_seen, last_seen`

func lockNetworkScopeTx(tx *sql.Tx, id int64) (*networkScopeRecord, error) {
	scope, err := scanNetworkScopeRecord(tx.QueryRow(`
SELECT `+networkScopeRecordColumns+`
FROM network_scopes
WHERE id=$1
FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNetworkScopeNotFound
	}
	return scope, err
}

func findNetworkScopeByKeyTx(tx *sql.Tx, ownerScopeID int64, key string) (*networkScopeRecord, error) {
	scope, err := scanNetworkScopeRecord(tx.QueryRow(`
SELECT `+networkScopeRecordColumns+`
FROM network_scopes
WHERE owner_scope_id=$1 AND scope_key=$2
LIMIT 1
FOR UPDATE`, ownerScopeID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return scope, err
}

func findNetworkScopeByCIDRsTx(tx *sql.Tx, ownerScopeID int64, cidrs []string, excludeID int64) (*networkScopeRecord, error) {
	if len(canonicalNetworkCIDRs(cidrs)) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(`
SELECT `+networkScopeRecordColumns+`
FROM network_scopes
WHERE owner_scope_id=$1 AND status <> 'archived' AND id <> $2
ORDER BY id
FOR UPDATE`, ownerScopeID, excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		scope, err := scanNetworkScopeRecord(rows)
		if err != nil {
			return nil, err
		}
		if sameNetworkCIDRs(scope.CIDRs, cidrs) {
			return scope, nil
		}
	}
	return nil, rows.Err()
}

func canonicalNetworkCIDRs(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(raw); err == nil {
			raw = network.String()
		}
		if seen[raw] {
			continue
		}
		seen[raw] = true
		out = append(out, raw)
	}
	sort.Strings(out)
	return out
}

func sameNetworkCIDRs(left, right []string) bool {
	leftNormalized := canonicalNetworkCIDRs(left)
	rightNormalized := canonicalNetworkCIDRs(right)
	if len(leftNormalized) != len(rightNormalized) {
		return false
	}
	for i := range leftNormalized {
		if leftNormalized[i] != rightNormalized[i] {
			return false
		}
	}
	return true
}

func reviveArchivedNetworkScopeTx(tx *sql.Tx, existing, source *networkScopeRecord) error {
	if existing == nil || existing.Status != "archived" || source.Status == "archived" {
		return nil
	}
	if _, err := tx.Exec(`
UPDATE network_scopes
SET status=$2, provisional=$3, updated_at=now()
WHERE id=$1`, existing.ID, source.Status, source.Provisional); err != nil {
		return err
	}
	existing.Status = source.Status
	existing.Provisional = source.Provisional
	return nil
}

func cloneNetworkScopeTx(tx *sql.Tx, source *networkScopeRecord, targetOwnerScopeID int64, key string) (int64, error) {
	labelsRaw, err := json.Marshal(source.Labels)
	if err != nil || len(labelsRaw) == 0 || string(labelsRaw) == "null" {
		labelsRaw = []byte("{}")
	}
	var id int64
	err = tx.QueryRow(`
INSERT INTO network_scopes(owner_scope_id, scope_key, name, scope_kind, cidrs, labels, provisional, status,
                           source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5::text[],$6::jsonb,$7,$8,$9,$10,$11,$12)
ON CONFLICT (owner_scope_id, scope_key) DO UPDATE SET updated_at=network_scopes.updated_at
RETURNING id`,
		targetOwnerScopeID, key, source.Name, source.ScopeKind, marshalStringArray(source.CIDRs), string(labelsRaw),
		source.Provisional, source.Status, source.SourceKind, source.SourceRef, source.FirstSeen, source.LastSeen,
	).Scan(&id)
	return id, err
}

func uniqueTargetNetworkScopeKeyTx(tx *sql.Tx, targetOwnerScopeID int64, source *networkScopeRecord) (string, error) {
	base := networkScopeKey(source.Name, canonicalNetworkCIDRs(source.CIDRs))
	if base == "" || base == "scope:" {
		base = fmt.Sprintf("scope:migrated:%d", source.ID)
	}
	candidates := []string{
		base,
		fmt.Sprintf("%s:from:%d", base, source.ID),
	}
	for i := 2; i < 1000; i++ {
		candidates = append(candidates, fmt.Sprintf("%s:from:%d:%d", base, source.ID, i))
	}
	for _, key := range candidates {
		existing, err := findNetworkScopeByKeyTx(tx, targetOwnerScopeID, key)
		if err != nil {
			return "", err
		}
		if existing == nil {
			return key, nil
		}
	}
	return "", fmt.Errorf("unable to allocate a network scope key for scope %d", source.ID)
}

func ensureNetworkScopeInOwnerTx(tx *sql.Tx, source *networkScopeRecord, targetOwnerScopeID int64) (int64, string, error) {
	key := source.ScopeKey
	if strings.TrimSpace(key) == "" {
		key = networkScopeKey(source.Name, canonicalNetworkCIDRs(source.CIDRs))
	}
	existing, err := findNetworkScopeByKeyTx(tx, targetOwnerScopeID, key)
	if err != nil {
		return 0, "", err
	}
	if existing != nil {
		if sameNetworkCIDRs(existing.CIDRs, source.CIDRs) {
			if err := reviveArchivedNetworkScopeTx(tx, existing, source); err != nil {
				return 0, "", err
			}
			return existing.ID, "reused", nil
		}
	}
	matched, err := findNetworkScopeByCIDRsTx(tx, targetOwnerScopeID, source.CIDRs, 0)
	if err != nil {
		return 0, "", err
	}
	if matched != nil {
		if err := reviveArchivedNetworkScopeTx(tx, matched, source); err != nil {
			return 0, "", err
		}
		return matched.ID, "reused", nil
	}
	if existing != nil {
		key, err = uniqueTargetNetworkScopeKeyTx(tx, targetOwnerScopeID, source)
		if err != nil {
			return 0, "", err
		}
	}
	id, err := cloneNetworkScopeTx(tx, source, targetOwnerScopeID, key)
	if err != nil {
		return 0, "", err
	}
	return id, "copied", nil
}

func networkScopeHasOtherRefsTx(tx *sql.Tx, scopeID int64, movedHostArray string) (bool, error) {
	var remaining bool
	err := tx.QueryRow(`
SELECT EXISTS (
           SELECT 1 FROM intranet_hosts
           WHERE network_scope_id=$1 AND NOT (ref_id = ANY($2::bigint[]))
       )
    OR EXISTS (
           SELECT 1 FROM intranet_host_addresses
           WHERE network_scope_id=$1 AND NOT (host_ref_id = ANY($2::bigint[]))
       )
    OR EXISTS (
           SELECT 1 FROM scan_jobs WHERE network_scope_id=$1
       )
    OR EXISTS (
           SELECT 1 FROM scan_schedules WHERE network_scope_id=$1
             AND deleted_at IS NULL
       )`, scopeID, movedHostArray).Scan(&remaining)
	return remaining, err
}

func archiveNetworkScopeIfUnusedTx(tx *sql.Tx, scopeID, ownerScopeID int64) error {
	_, err := tx.Exec(`
UPDATE network_scopes ns
SET status='archived', updated_at=now()
WHERE ns.id=$1
  AND ns.owner_scope_id=$2
  AND ns.status <> 'archived'
  AND NOT EXISTS (SELECT 1 FROM intranet_hosts h WHERE h.network_scope_id=ns.id)
  AND NOT EXISTS (SELECT 1 FROM intranet_host_addresses a WHERE a.network_scope_id=ns.id)
  AND NOT EXISTS (
      SELECT 1 FROM scan_jobs j
      WHERE j.network_scope_id=ns.id
        AND j.status IN ('draft','queued','running','paused','cancelling')
  )
  AND NOT EXISTS (
      SELECT 1 FROM scan_schedules s
      WHERE s.network_scope_id=ns.id AND s.deleted_at IS NULL
  )`, scopeID, ownerScopeID)
	return err
}

func writeNetworkScopeAuditTx(
	tx *sql.Tx,
	entityRefID int64,
	action string,
	fromOwnerScopeID, toOwnerScopeID int64,
	actor string,
	detail networkScopeReassignChange,
) error {
	raw, err := json.Marshal(map[string]any{"network_scope": detail})
	if err != nil {
		return err
	}
	_, err = tx.Exec(`
INSERT INTO asset_scope_audit(entity_ref_id, action, from_owner_scope_id, to_owner_scope_id, actor, detail)
VALUES (NULLIF($1::bigint,0), $2, $3, $4, $5, $6::jsonb)`,
		entityRefID, action, fromOwnerScopeID, toOwnerScopeID, actor, string(raw))
	return err
}

func reassignNetworkScopeForOwnerTx(
	tx *sql.Tx,
	source *networkScopeRecord,
	sourceOwnerScopeID, targetOwnerScopeID int64,
	movedHostIDs []int64,
	actor string,
	auditRefID int64,
) (networkScopeReassignChange, error) {
	change := networkScopeReassignChange{
		SourceScopeID:      source.ID,
		TargetScopeID:      source.ID,
		SourceOwnerScopeID: source.OwnerScopeID,
		TargetOwnerScopeID: targetOwnerScopeID,
		Name:               source.Name,
		CIDRs:              canonicalNetworkCIDRs(source.CIDRs),
		MovedHosts:         len(movedHostIDs),
	}
	if source.OwnerScopeID == targetOwnerScopeID {
		change.Outcome = "kept"
		return change, nil
	}

	movedHostArray := marshalInt64Array(movedHostIDs)
	remaining, err := networkScopeHasOtherRefsTx(tx, source.ID, movedHostArray)
	if err != nil {
		return change, err
	}
	originOwnerScopeID := source.OwnerScopeID
	switch {
	case originOwnerScopeID != sourceOwnerScopeID:
		targetID, reused, err := ensureNetworkScopeInOwnerTx(tx, source, targetOwnerScopeID)
		if err != nil {
			return change, err
		}
		change.TargetScopeID = targetID
		change.Outcome = "copied"
		if reused == "reused" {
			change.Outcome = "copied_reused"
		}
	case !remaining:
		existing, err := findNetworkScopeByKeyTx(tx, targetOwnerScopeID, source.ScopeKey)
		if err != nil {
			return change, err
		}
		merged, err := findNetworkScopeByCIDRsTx(tx, targetOwnerScopeID, source.CIDRs, 0)
		if err != nil {
			return change, err
		}
		switch {
		case merged != nil:
			if err := reviveArchivedNetworkScopeTx(tx, merged, source); err != nil {
				return change, err
			}
			change.TargetScopeID = merged.ID
			change.Outcome = "merged"
		case existing == nil:
			if _, err := tx.Exec(`
UPDATE network_scopes
SET owner_scope_id=$1, updated_at=now()
WHERE id=$2`, targetOwnerScopeID, source.ID); err != nil {
				return change, err
			}
			change.Outcome = "moved"
		default:
			key, err := uniqueTargetNetworkScopeKeyTx(tx, targetOwnerScopeID, source)
			if err != nil {
				return change, err
			}
			if _, err := tx.Exec(`
UPDATE network_scopes
SET owner_scope_id=$1, scope_key=$2, updated_at=now()
WHERE id=$3`, targetOwnerScopeID, key, source.ID); err != nil {
				return change, err
			}
			change.Outcome = "moved"
		}
	default:
		targetID, reused, err := ensureNetworkScopeInOwnerTx(tx, source, targetOwnerScopeID)
		if err != nil {
			return change, err
		}
		change.TargetScopeID = targetID
		change.Outcome = "copied"
		if reused == "reused" {
			change.Outcome = "copied_reused"
		}
	}

	if change.TargetScopeID != source.ID && len(movedHostIDs) > 0 {
		if _, err := tx.Exec(`
UPDATE intranet_hosts
SET network_scope_id=$1, updated_at=now()
WHERE network_scope_id=$2 AND ref_id = ANY($3::bigint[])`,
			change.TargetScopeID, source.ID, movedHostArray); err != nil {
			return change, err
		}
		if _, err := tx.Exec(`
UPDATE intranet_host_addresses
SET network_scope_id=$1, updated_at=now()
WHERE network_scope_id=$2 AND host_ref_id = ANY($3::bigint[])`,
			change.TargetScopeID, source.ID, movedHostArray); err != nil {
			return change, err
		}
	}
	if originOwnerScopeID == sourceOwnerScopeID && change.TargetScopeID != source.ID {
		if err := archiveNetworkScopeIfUnusedTx(tx, source.ID, sourceOwnerScopeID); err != nil {
			return change, err
		}
	}

	action := "network_scope_copy"
	switch change.Outcome {
	case "moved":
		action = "network_scope_reassign"
	case "merged":
		action = "network_scope_merge"
	}
	if err := writeNetworkScopeAuditTx(
		tx, auditRefID, action, originOwnerScopeID, targetOwnerScopeID, actor, change,
	); err != nil {
		return change, err
	}
	return change, nil
}

func reconcileMovedHostNetworkScopesTx(
	tx *sql.Tx,
	sourceOwnerScopeID, targetOwnerScopeID int64,
	movedHostIDs []int64,
	extraScopeIDs []int64,
	actor string,
	auditRefID int64,
) ([]networkScopeReassignChange, error) {
	scopeIDs := map[int64]bool{}
	for _, scopeID := range extraScopeIDs {
		if scopeID > 0 {
			scopeIDs[scopeID] = true
		}
	}
	if len(movedHostIDs) > 0 {
		rows, err := tx.Query(`
SELECT DISTINCT network_scope_id
FROM (
    SELECT network_scope_id
    FROM intranet_hosts
    WHERE ref_id = ANY($1::bigint[]) AND network_scope_id IS NOT NULL
    UNION
    SELECT a.network_scope_id
    FROM intranet_host_addresses a
    WHERE a.host_ref_id = ANY($1::bigint[]) AND a.network_scope_id IS NOT NULL
) refs
ORDER BY network_scope_id`, marshalInt64Array(movedHostIDs))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var scopeID int64
			if err := rows.Scan(&scopeID); err != nil {
				rows.Close()
				return nil, err
			}
			scopeIDs[scopeID] = true
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(scopeIDs) == 0 {
		return nil, nil
	}
	ordered := make([]int64, 0, len(scopeIDs))
	for scopeID := range scopeIDs {
		ordered = append(ordered, scopeID)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })

	changes := make([]networkScopeReassignChange, 0, len(ordered))
	for _, scopeID := range ordered {
		source, err := lockNetworkScopeTx(tx, scopeID)
		if err != nil {
			return nil, err
		}
		change, err := reassignNetworkScopeForOwnerTx(
			tx, source, sourceOwnerScopeID, targetOwnerScopeID, movedHostIDs, actor, auditRefID,
		)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func collectHostRefIDsForNetworkScopeTx(tx *sql.Tx, ownerScopeID, scopeID int64) ([]int64, error) {
	rows, err := tx.Query(`
SELECT DISTINCT h.ref_id
FROM intranet_hosts h
JOIN asset_refs r
  ON r.id=h.ref_id
 AND r.owner_scope_id=$1
 AND r.plane=$3
 AND r.kind='host'
WHERE h.owner_scope_id=$1
  AND (
      h.network_scope_id=$2
      OR EXISTS (
          SELECT 1
          FROM intranet_host_addresses a
          WHERE a.host_ref_id=h.ref_id AND a.network_scope_id=$2
      )
  )
ORDER BY h.ref_id`, ownerScopeID, scopeID, AssetPlaneIntranet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0)
	for rows.Next() {
		var refID int64
		if err := rows.Scan(&refID); err != nil {
			return nil, err
		}
		out = append(out, refID)
	}
	return out, rows.Err()
}

// ReassignNetworkScopeOwner moves a network scope and every intranet host
// bound to it to another owner scope. Active scan jobs and schedules must be
// detached first. Historical jobs keep their original scope row; the target
// receives a cloned or merged scope while the source is archived when unused.
func (s *AssetPlaneStore) ReassignNetworkScopeOwner(current AssetOwnerScope, id int64, target AssetOwnerScope, actor string) (*AssetPlaneNetworkScope, error) {
	if current.Kind != "company" && current.Kind != "unassigned" {
		return nil, errors.New("current owner scope must be a company or unassigned")
	}
	if target.Kind != "company" && target.Kind != "unassigned" {
		return nil, errors.New("target owner scope must be a company or unassigned")
	}
	if target.Kind != "company" {
		return nil, ErrIntranetCompanyRequired
	}
	if id <= 0 {
		return nil, ErrNetworkScopeNotFound
	}
	if current.ID <= 0 || target.ID <= 0 {
		return nil, ErrAssetOwnerScopeNotFound
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	source, err := lockNetworkScopeTx(tx, id)
	if err != nil {
		return nil, err
	}
	if source.OwnerScopeID != current.ID {
		return nil, ErrNetworkScopeNotFound
	}
	var targetExists bool
	if err := tx.QueryRow(`
SELECT EXISTS(SELECT 1 FROM asset_owner_scopes WHERE id=$1 AND kind=$2)`,
		target.ID, target.Kind).Scan(&targetExists); err != nil {
		return nil, err
	}
	if !targetExists {
		return nil, ErrAssetOwnerScopeNotFound
	}
	if target.ID == current.ID {
		_ = tx.Rollback()
		return s.GetNetworkScope(target, id)
	}

	var inUse bool
	if err := tx.QueryRow(`
SELECT EXISTS(
        SELECT 1 FROM scan_schedules
        WHERE network_scope_id=$1 AND deleted_at IS NULL
    )
    OR EXISTS(
        SELECT 1 FROM scan_jobs
        WHERE network_scope_id=$1
          AND status IN ('draft','queued','running','paused','cancelling')
    )`, id).Scan(&inUse); err != nil {
		return nil, err
	}
	if inUse {
		return nil, fmt.Errorf("%w: network scope is still bound to active scan jobs or schedules", ErrAssetPlaneOwnerConflict)
	}

	hostIDs, err := collectHostRefIDsForNetworkScopeTx(tx, current.ID, id)
	if err != nil {
		return nil, err
	}
	var plan *planeReassignPlan
	if len(hostIDs) > 0 {
		plan, err = collectPlaneReassignPlanTx(tx, hostIDs...)
		if err != nil {
			return nil, err
		}
		if err := s.checkPlaneReassignConflictsTx(tx, AssetPlaneIntranet, plan.refs, target.ID); err != nil {
			return nil, err
		}
		if _, err := applyPlaneOwnerMoveTx(tx, AssetPlaneIntranet, plan, target.ID); err != nil {
			return nil, err
		}
	}

	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "api"
	}
	changes, err := reconcileMovedHostNetworkScopesTx(
		tx, current.ID, target.ID, hostIDs, []int64{id}, actor, 0,
	)
	if err != nil {
		return nil, err
	}
	targetScopeID := id
	for _, change := range changes {
		if change.SourceScopeID == id {
			targetScopeID = change.TargetScopeID
			break
		}
	}
	if len(hostIDs) > 0 {
		detailRaw, err := json.Marshal(map[string]any{
			"via":                 "network_scope_reassign",
			"network_scope_id":    id,
			"target_scope_id":     targetScopeID,
			"moved_refs":          len(plan.movedIDs),
			"moved_network_hosts": len(hostIDs),
		})
		if err != nil {
			return nil, err
		}
		for _, hostRefID := range hostIDs {
			if _, err := tx.Exec(`
INSERT INTO asset_scope_audit(entity_ref_id, action, from_owner_scope_id, to_owner_scope_id, actor, detail)
VALUES ($1, 'reassign', $2, $3, $4, $5::jsonb)`,
				hostRefID, current.ID, target.ID, actor, string(detailRaw)); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetNetworkScope(target, targetScopeID)
}
