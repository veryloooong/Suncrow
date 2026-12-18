-- Offline materialization of already stored observations and source rows, and
-- one-time re-opening of completion lanes that only produced summary fields.

ALTER TABLE scan_observations
    ADD COLUMN IF NOT EXISTS collection_materialized_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_scan_observations_collection_pending
    ON scan_observations (id)
    WHERE collection_materialized_at IS NULL;

ALTER TABLE asset_source_run_items
    ADD COLUMN IF NOT EXISTS collection_materialized_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_asset_source_run_items_collection_pending
    ON asset_source_run_items (id)
    WHERE imported AND collection_materialized_at IS NULL;

-- Old HTTP completion rows were marked done from status_code alone. Re-open
-- them once so the fixed claim predicate can collect structured HTTP details.
UPDATE asset_completion c
SET next_attempt_at = now(), updated_at = now()
FROM assets a
WHERE c.asset_id = a.id
  AND c.kind = 'http'
  AND c.state IN ('done', 'skipped', 'failed')
  AND COALESCE(a.url, '') <> ''
  AND NOT EXISTS (
      SELECT 1 FROM asset_http_details h WHERE h.asset_id = a.id
  );

-- The same blind spot exists for DNS: record_value is a summary, not the
-- structured DNS table. Re-open rows that have no structured DNS records.
UPDATE asset_completion c
SET next_attempt_at = now(), updated_at = now()
FROM assets a
WHERE c.asset_id = a.id
  AND c.kind = 'dns'
  AND c.state IN ('done', 'skipped', 'failed')
  AND (COALESCE(a.domain, '') <> '' OR COALESCE(a.root_domain, '') <> '')
  AND NOT EXISTS (
      SELECT 1 FROM asset_dns_records d WHERE d.asset_id = a.id
  );
