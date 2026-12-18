package db

import (
	"fmt"
	"time"
)

// CollectionBackfillCandidates returns assets that were marked complete by the
// old summary-only collector but have no rows in the structured tables that
// 0075 introduced. The completion timestamp acts as a cooldown so a repeated
// operator click (or a later scheduled pass) does not re-probe the same host
// every tick when it legitimately has no records.
func (s *AssetStore) CollectionBackfillCandidates(companyID int64, limit int, cooldown time.Duration) (dns, http, identity, discovery []int64, err error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if cooldown <= 0 {
		cooldown = 7 * 24 * time.Hour
	}
	secs := int(cooldown.Seconds())
	if secs < 60 {
		secs = 60
	}

	dns, err = s.queryBackfillIDs(`
SELECT a.id
FROM assets a
JOIN asset_completion c ON c.asset_id=a.id AND c.kind='dns' AND c.state IN ('done','skipped','failed')
WHERE NOT EXISTS (
        SELECT 1 FROM asset_dns_records d WHERE d.asset_id=a.id AND d.source='enrich'
    )
  AND (COALESCE(a.domain,'') <> '' OR COALESCE(a.root_domain,'') <> '' OR COALESCE(a.url,'') <> '')
  AND ($1::bigint = 0 OR a.company_id = $1)
  AND (c.last_attempt_at IS NULL OR c.last_attempt_at < now() - make_interval(secs => $3::int))
ORDER BY c.last_attempt_at NULLS FIRST, a.id
LIMIT $2`, companyID, limit, secs)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("dns backfill candidates: %w", err)
	}

	http, err = s.queryBackfillIDs(`
SELECT a.id
FROM assets a
JOIN asset_completion c ON c.asset_id=a.id AND c.kind='http' AND c.state IN ('done','skipped','failed')
WHERE COALESCE(a.url,'') <> ''
  AND NOT EXISTS (SELECT 1 FROM asset_http_details h WHERE h.asset_id=a.id)
  AND EXISTS (
      SELECT 1 FROM tasks t
      WHERE t.id = ANY(COALESCE(a.task_ids, '{}'::bigint[]))
        AND t.deleted_at IS NULL
  )
  AND ($1::bigint = 0 OR a.company_id = $1)
  AND (c.last_attempt_at IS NULL OR c.last_attempt_at < now() - make_interval(secs => $3::int))
ORDER BY c.last_attempt_at NULLS FIRST, a.id
LIMIT $2`, companyID, limit, secs)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("http backfill candidates: %w", err)
	}

	identity, err = s.queryBackfillIDs(`
SELECT a.id
FROM assets a
LEFT JOIN asset_completion c ON c.asset_id=a.id AND c.kind='identity'
WHERE (
        (a.type='ip'
         AND COALESCE(a.ip,'') <> ''
         AND NOT EXISTS (
             SELECT 1 FROM asset_identities i WHERE i.asset_id=a.id AND i.kind='asn'
         ))
        OR
        (a.type IN ('root_domain','subdomain')
         AND COALESCE(NULLIF(a.root_domain,''), NULLIF(a.domain,'')) IS NOT NULL
         AND NOT EXISTS (
             SELECT 1 FROM asset_identities i WHERE i.asset_id=a.id AND i.kind='rdap'
         ))
      )
  AND ($1::bigint = 0 OR a.company_id = $1)
  AND (c.asset_id IS NULL OR c.last_attempt_at IS NULL
       OR c.last_attempt_at < now() - make_interval(secs => $3::int))
ORDER BY c.last_attempt_at NULLS FIRST, a.id
LIMIT $2`, companyID, limit, secs)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("identity backfill candidates: %w", err)
	}

	discovery, err = s.queryBackfillIDs(`
SELECT a.id
FROM assets a
LEFT JOIN asset_completion c ON c.asset_id=a.id AND c.kind='discovery'
WHERE a.type='root_domain'
  AND COALESCE(a.domain,'') <> ''
  AND ($1::bigint = 0 OR a.company_id = $1)
  AND (c.asset_id IS NULL OR c.last_attempt_at IS NULL
       OR c.last_attempt_at < now() - make_interval(secs => $3::int))
ORDER BY c.last_attempt_at NULLS FIRST, a.last_seen DESC NULLS LAST, a.id
LIMIT $2`, companyID, limit, secs)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("discovery backfill candidates: %w", err)
	}
	return dns, http, identity, discovery, nil
}

func (s *AssetStore) queryBackfillIDs(query string, companyID int64, limit, cooldownSecs int) ([]int64, error) {
	rows, err := s.db.Query(query, companyID, limit, cooldownSecs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0, limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
