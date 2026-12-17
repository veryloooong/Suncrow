package db

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// prefixedNodeCols mirrors nodeCols with an alias, for queries that join
// exploration_nodes with another table carrying an `id` of its own.
const prefixedNodeCols = `n.id, n.kind, n.payload, n.priority, n.state, ` +
	`COALESCE(n.origin,''), COALESCE(n.owner,''), COALESCE(n.blocked_reason,''), ` +
	`COALESCE(n.delete_reason,''), n.created_at`

// FindingsSharingAssets returns finding nodes from OTHER tasks that are anchored to
// at least one of assetIDs.
//
// ListByKindWithSources covers the task's own findings plus its directly related
// tasks (task_relations). Two tasks run independently against the same target are
// NOT related, so a defect registered in one and re-registered in the other is
// invisible to a dedup check built only on that pool — measured live: three such
// duplicates across two tasks, all answered "distinct" because the question never
// offered them. Assets are the join that catches them.
//
// Returned nodes carry Inherited=true and SourceTaskID so callers can mark them as
// belonging to another task (read-only for extension).
func (s *ExplorationStore) FindingsSharingAssets(assetIDs []int64, excludeTask int64, limit int) ([]*Node, error) {
	if len(assetIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		// 50: самый широкий наблюдённый пул по ассету — 31 находка на ассете [1]
		// (53 находки в графе, 2026-11-22), запас 1.6x; вызывающий всё равно отбирает
		// из результата не больше triageMaxExisting, так что 50 — верхняя граница запроса.
		// при превышении: хвост по f.id DESC отбрасывается, вопрос всё равно ограничен.
		limit = 50
	}
	// One containment per asset, OR-joined: asset_ids is a jsonb array and the GIN
	// index (jsonb_path_ops) serves @>, not a list-membership operator.
	ors := make([]string, 0, len(assetIDs))
	args := []any{excludeTask}
	for _, id := range assetIDs {
		args = append(args, "["+itoa(id)+"]")
		ors = append(ors, "f.asset_ids @> $"+itoa(int64(len(args)))+"::jsonb")
	}
	args = append(args, limit)
	q := `SELECT ` + prefixedNodeCols + `, f.id, f.task_id
	      FROM findings f
	      JOIN exploration_nodes n ON n.id = f.node_id
	      WHERE f.task_id <> $1 AND f.duplicate_of IS NULL AND (` + strings.Join(ors, " OR ") + `)
	      ORDER BY f.id DESC LIMIT $` + itoa(int64(len(args)))
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Node
	for rows.Next() {
		var n Node
		var payload []byte
		var findingID, taskID int64
		if err := rows.Scan(&n.ID, &n.Kind, &payload, &n.Priority, &n.State, &n.Origin, &n.Owner,
			&n.BlockedReason, &n.DeleteReason, &n.CreatedAt, &findingID, &taskID); err != nil {
			return nil, err
		}
		n.Payload = payload
		n.FindingID = findingID
		n.SourceTaskID = taskID
		n.Inherited = true
		out = append(out, &n)
	}
	return out, rows.Err()
}

// FindingDedupMeta carries the finding metadata needed by deterministic
// fingerprint deduplication (#473) without requiring any schema migration.
type FindingDedupMeta struct {
	AssetIDs    []int64
	AssetRefIDs []int64
	Status      string
	DuplicateOf *int64
}

// FindingByFingerprint returns the active canonical observation for an exact
// persisted identity. This indexed lookup is the unbounded path; agent-side
// candidate lists are only a fallback for rows whose stored identity is stale.
func (s *ExplorationStore) FindingByFingerprint(fingerprint string) (findingID, nodeID int64, found bool, err error) {
	if strings.TrimSpace(fingerprint) == "" {
		return 0, 0, false, nil
	}
	err = s.db.QueryRow(`SELECT id, COALESCE(node_id,0) FROM findings
WHERE fingerprint=$1 AND duplicate_of IS NULL AND dedup_bypass=FALSE
  AND LOWER(BTRIM(COALESCE(status,'pending'))) NOT IN ('false_positive','ignored','duplicate')
ORDER BY CASE LOWER(BTRIM(COALESCE(status,'pending')))
           WHEN 'confirmed' THEN 0 WHEN 'in_progress' THEN 1 WHEN 'pending' THEN 2 ELSE 3 END,
         created_at, id
LIMIT 1`, fingerprint).Scan(&findingID, &nodeID)
	if err == sql.ErrNoRows {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	return findingID, nodeID, true, nil
}

// FindingDedupMetadata returns asset_ids and status keyed by finding id.
func (s *ExplorationStore) FindingDedupMetadata(findingIDs []int64) (map[int64]FindingDedupMeta, error) {
	out := make(map[int64]FindingDedupMeta, len(findingIDs))
	if len(findingIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, 0, len(findingIDs))
	args := make([]any, 0, len(findingIDs))
	seen := make(map[int64]struct{}, len(findingIDs))
	for _, id := range findingIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id)
		placeholders = append(placeholders, "$"+itoa(int64(len(args))))
	}
	if len(args) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(
		`SELECT id, COALESCE(asset_ids, '[]'::jsonb), COALESCE(status, 'pending'), duplicate_of FROM findings WHERE id IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var rawAssets []byte
		var status string
		var duplicateOf sql.NullInt64
		if err := rows.Scan(&id, &rawAssets, &status, &duplicateOf); err != nil {
			return nil, err
		}
		var aids []int64
		_ = json.Unmarshal(rawAssets, &aids)
		m := FindingDedupMeta{AssetIDs: aids, Status: status}
		if duplicateOf.Valid {
			v := duplicateOf.Int64
			m.DuplicateOf = &v
		}
		out[id] = m
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	refRows, err := s.db.Query(
		`SELECT finding_id, asset_ref_id FROM finding_asset_refs WHERE finding_id = ANY($1::bigint[])`,
		formatBigintArray(findingIDs),
	)
	if err != nil {
		return out, err
	}
	defer refRows.Close()
	for refRows.Next() {
		var findingID, refID int64
		if err := refRows.Scan(&findingID, &refID); err != nil {
			return out, err
		}
		m := out[findingID]
		m.AssetRefIDs = append(m.AssetRefIDs, refID)
		out[findingID] = m
	}
	return out, refRows.Err()
}

// FindingsSharingRefs returns finding nodes from OTHER tasks that reference at
// least one of refIDs through finding_asset_refs.
func (s *ExplorationStore) FindingsSharingRefs(refIDs []int64, excludeTask int64, limit int) ([]*Node, error) {
	refIDs = sortedUniqueInt64(refIDs)
	if len(refIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT `+prefixedNodeCols+`, f.id, f.task_id
FROM findings f
JOIN exploration_nodes n ON n.id = f.node_id
WHERE f.task_id <> $1 AND f.duplicate_of IS NULL
  AND EXISTS (
      SELECT 1 FROM finding_asset_refs far
      WHERE far.finding_id = f.id
        AND far.asset_ref_id = ANY($2::bigint[])
  )
ORDER BY f.id DESC
LIMIT $3`, excludeTask, formatBigintArray(refIDs), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Node
	for rows.Next() {
		var n Node
		var payload []byte
		var findingID, taskID int64
		if err := rows.Scan(&n.ID, &n.Kind, &payload, &n.Priority, &n.State, &n.Origin, &n.Owner,
			&n.BlockedReason, &n.DeleteReason, &n.CreatedAt, &findingID, &taskID); err != nil {
			return nil, err
		}
		n.Payload = payload
		n.FindingID = findingID
		n.SourceTaskID = taskID
		n.Inherited = true
		out = append(out, &n)
	}
	return out, rows.Err()
}
