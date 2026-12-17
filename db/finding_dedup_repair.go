package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const findingDedupRepairSetting = "finding_dedup_backfill_version"
const findingDedupRepairVersion = "fp3"

type findingDedupRepairRow struct {
	id             int64
	taskID         int64
	vulnClass      string
	name           string
	severity       string
	summary        string
	evidence       string
	assetIDs       []int64
	assetRefIDs    []int64
	status         string
	dedupKey       string
	duplicateOf    int64
	dedupBypass    bool
	createdAt      time.Time
	fingerprint    string
	repairedKey    string
	repairedParent int64
}

// repairFindingDedup backfills the active fingerprint version and connects
// high-confidence historical duplicates. It retains every row and all of its
// evidence, and runs once per identity-rule version under a table lock.
func (d *DB) repairFindingDedup(ctx context.Context) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finding dedup repair: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7421901183)`); err != nil {
		return fmt.Errorf("lock finding dedup repair: %w", err)
	}
	var version string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, findingDedupRepairSetting).Scan(&version)
	if err == nil && version == findingDedupRepairVersion {
		return tx.Commit()
	}
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("read finding dedup repair version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE findings, finding_asset_refs IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("lock finding rows for dedup repair: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
SELECT id, COALESCE(task_id,0), COALESCE(vulnclass,''), COALESCE(name,''),
       COALESCE(severity,''), COALESCE(summary,''), COALESCE(evidence,''),
       COALESCE(asset_ids,'[]'::jsonb), COALESCE(status,'pending'),
       COALESCE(dedup_key,''), COALESCE(duplicate_of,0), dedup_bypass, created_at
FROM findings ORDER BY id`)
	if err != nil {
		return fmt.Errorf("read findings for dedup repair: %w", err)
	}
	byID := make(map[int64]*findingDedupRepairRow)
	ordered := make([]*findingDedupRepairRow, 0)
	for rows.Next() {
		row := &findingDedupRepairRow{}
		var rawAssets []byte
		if err := rows.Scan(&row.id, &row.taskID, &row.vulnClass, &row.name, &row.severity,
			&row.summary, &row.evidence, &rawAssets, &row.status, &row.dedupKey,
			&row.duplicateOf, &row.dedupBypass, &row.createdAt); err != nil {
			rows.Close()
			return fmt.Errorf("scan finding for dedup repair: %w", err)
		}
		_ = json.Unmarshal(rawAssets, &row.assetIDs)
		row.status = strings.ToLower(strings.TrimSpace(row.status))
		row.repairedParent = row.duplicateOf
		byID[row.id] = row
		ordered = append(ordered, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate findings for dedup repair: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close findings for dedup repair: %w", err)
	}
	refRows, err := tx.QueryContext(ctx, `SELECT finding_id, asset_ref_id FROM finding_asset_refs ORDER BY finding_id, asset_ref_id`)
	if err != nil {
		return fmt.Errorf("read finding asset references for dedup repair: %w", err)
	}
	for refRows.Next() {
		var findingID, refID int64
		if err := refRows.Scan(&findingID, &refID); err != nil {
			refRows.Close()
			return fmt.Errorf("scan finding asset reference for dedup repair: %w", err)
		}
		if row := byID[findingID]; row != nil {
			row.assetRefIDs = append(row.assetRefIDs, refID)
		}
	}
	if err := refRows.Err(); err != nil {
		refRows.Close()
		return fmt.Errorf("iterate finding asset references for dedup repair: %w", err)
	}
	if err := refRows.Close(); err != nil {
		return fmt.Errorf("close finding asset references for dedup repair: %w", err)
	}

	groups := make(map[string][]*findingDedupRepairRow)
	for _, row := range ordered {
		row.fingerprint = FindingFingerprint(RecordFindingInput{
			TaskID: row.taskID, VulnClass: row.vulnClass, Name: row.name, Severity: row.severity,
			Summary: row.summary, Evidence: row.evidence, AssetIDs: row.assetIDs, AssetRefIDs: row.assetRefIDs,
		})
		if row.fingerprint != "" && !row.dedupBypass {
			groups[row.fingerprint] = append(groups[row.fingerprint], row)
		}
	}
	assigned := make(map[int64]bool)
	for fingerprint, group := range groups {
		if len(group) < 2 {
			continue
		}
		// Keep a live existing canonical row when possible. If every observation
		// was dismissed, preserve one historical root without reserving its key.
		candidates := make([]*findingDedupRepairRow, 0, len(group))
		for _, row := range group {
			if !dismissesFindingDedup(row.status) {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) == 0 {
			candidates = append(candidates, group...)
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			aWasRoot := a.duplicateOf == 0 && a.dedupKey != ""
			bWasRoot := b.duplicateOf == 0 && b.dedupKey != ""
			if aWasRoot != bWasRoot {
				return aWasRoot
			}
			if findingDedupStatusRank(a.status) != findingDedupStatusRank(b.status) {
				return findingDedupStatusRank(a.status) < findingDedupStatusRank(b.status)
			}
			if !a.createdAt.Equal(b.createdAt) {
				return a.createdAt.Before(b.createdAt)
			}
			return a.id < b.id
		})
		root := candidates[0]
		root.repairedParent = 0
		if !dismissesFindingDedup(root.status) {
			root.repairedKey = fingerprint
		}
		for _, row := range group {
			row.fingerprint = fingerprint
			assigned[row.id] = true
			if row.id != root.id {
				row.repairedKey = ""
				row.repairedParent = root.id
			}
		}
	}
	for _, row := range ordered {
		if row.dedupBypass {
			row.repairedKey = ""
			row.repairedParent = 0
			continue
		}
		if assigned[row.id] {
			continue
		}
		row.repairedKey = ""
		if canonicalID := repairCanonicalFindingID(row.duplicateOf, byID); canonicalID > 0 {
			row.repairedParent = canonicalID
			continue
		}
		row.repairedParent = 0
		if row.fingerprint != "" && !dismissesFindingDedup(row.status) {
			row.repairedKey = row.fingerprint
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET dedup_key=''`); err != nil {
		return fmt.Errorf("clear old finding dedup keys: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `UPDATE findings SET fingerprint=$1, dedup_key=$2, duplicate_of=NULLIF($3,0) WHERE id=$4`)
	if err != nil {
		return fmt.Errorf("prepare finding dedup backfill: %w", err)
	}
	for _, row := range ordered {
		if _, err := stmt.ExecContext(ctx, row.fingerprint, row.repairedKey, row.repairedParent, row.id); err != nil {
			stmt.Close()
			return fmt.Errorf("backfill finding %d: %w", row.id, err)
		}
	}
	if err := stmt.Close(); err != nil {
		return fmt.Errorf("close finding dedup backfill: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO settings(key,value) VALUES($1,$2)
ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, findingDedupRepairSetting, findingDedupRepairVersion); err != nil {
		return fmt.Errorf("record finding dedup repair version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finding dedup repair: %w", err)
	}
	return nil
}

func repairCanonicalFindingID(findingID int64, byID map[int64]*findingDedupRepairRow) int64 {
	seen := make(map[int64]bool)
	for findingID > 0 && !seen[findingID] {
		seen[findingID] = true
		row := byID[findingID]
		if row == nil {
			return 0
		}
		if row.duplicateOf == 0 {
			if dismissesFindingDedup(row.status) {
				return 0
			}
			return row.id
		}
		findingID = row.duplicateOf
	}
	return 0
}

func findingDedupStatusRank(status string) int {
	switch status {
	case FindingConfirmed:
		return 0
	case FindingInProgress:
		return 1
	case FindingPending:
		return 2
	case FindingResolved, FindingFixed:
		return 3
	case FindingRiskAccepted:
		return 4
	default:
		return 5
	}
}

func findingIDsForTaskTx(ctx context.Context, tx *sql.Tx, taskID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM findings WHERE task_id=$1 ORDER BY id`, taskID)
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// rehomeFindingDedupRootsTx keeps duplicate observations attached to a live
// canonical row when one or more findings are explicitly deleted. The rows
// being deleted are excluded as possible replacements.
func rehomeFindingDedupRootsTx(ctx context.Context, tx *sql.Tx, deleteIDs []int64) error {
	deleteIDs = sortedUniqueInt64(deleteIDs)
	if len(deleteIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.id, f.dedup_key FROM findings f
WHERE f.id=ANY($1::bigint[]) AND f.duplicate_of IS NULL
  AND EXISTS (SELECT 1 FROM findings child WHERE child.duplicate_of=f.id)
ORDER BY f.id FOR UPDATE`, formatBigintArray(deleteIDs))
	if err != nil {
		return err
	}
	type root struct {
		id  int64
		key string
	}
	var roots []root
	for rows.Next() {
		var r root
		if err := rows.Scan(&r.id, &r.key); err != nil {
			rows.Close()
			return err
		}
		roots = append(roots, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range roots {
		var childID int64
		var childStatus string
		err := tx.QueryRowContext(ctx, `SELECT id, COALESCE(status,'pending') FROM findings
WHERE duplicate_of=$1 AND NOT (id=ANY($2::bigint[]))
ORDER BY CASE WHEN status IN ('false_positive','ignored','duplicate') THEN 1 ELSE 0 END,
         created_at, id LIMIT 1 FOR UPDATE`, r.id, formatBigintArray(deleteIDs)).Scan(&childID, &childStatus)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE findings SET dedup_key='' WHERE id=$1`, r.id); err != nil {
			return err
		}
		childKey := ""
		if !dismissesFindingDedup(childStatus) {
			childKey = r.key
		}
		if _, err := tx.ExecContext(ctx, `UPDATE findings SET duplicate_of=NULL, dedup_key=$1 WHERE id=$2`, childKey, childID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `WITH RECURSIVE descendants(id) AS (
    SELECT id FROM findings WHERE duplicate_of=$1 AND NOT (id=ANY($3::bigint[]))
    UNION
    SELECT f.id FROM findings f JOIN descendants d ON f.duplicate_of=d.id
    WHERE NOT (f.id=ANY($3::bigint[]))
)
UPDATE findings SET duplicate_of=$2
WHERE id IN (SELECT id FROM descendants) AND id<>$2`, r.id, childID, formatBigintArray(deleteIDs)); err != nil {
			return err
		}
	}
	return nil
}
