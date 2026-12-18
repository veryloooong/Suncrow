-- Unified source priority for provenance and structured collection writes.
--
-- A single SQL definition replaces the partial CASE expressions that used to
-- live in RecordAssetProvenance. Keep asset_source_priority aligned with
-- assetSourcePriorities in db/asset_provenance.go.

CREATE OR REPLACE FUNCTION asset_source_priority(kind TEXT)
RETURNS INTEGER
LANGUAGE SQL
IMMUTABLE
AS $$
    SELECT CASE lower(COALESCE(btrim(kind), ''))
        WHEN 'manual' THEN 100
        WHEN 'scan' THEN 80
        WHEN 'traffic' THEN 70
        WHEN 'agent' THEN 60
        WHEN 'collector' THEN 45
        WHEN 'fofa' THEN 40
        WHEN 'hunter' THEN 38
        WHEN 'appstore' THEN 36
        WHEN 'scopesentry' THEN 35
        WHEN 'icp' THEN 34
        WHEN 'import' THEN 30
        WHEN 'ct' THEN 25
        WHEN 'passive_dns' THEN 24
        WHEN 'system' THEN 20
        ELSE 0
    END
$$;

-- Collection rows carry an engine/source label such as enrich, httpx, naabu,
-- fofa or hunter rather than a provenance channel. Active observation paths
-- outrank external indexes, while unknown engines remain above index imports
-- so a newly added scanner is never silently discarded.
CREATE OR REPLACE FUNCTION asset_collection_source_priority(source TEXT)
RETURNS INTEGER
LANGUAGE SQL
IMMUTABLE
AS $$
    SELECT CASE lower(COALESCE(btrim(source), ''))
        WHEN 'manual' THEN 100
        WHEN 'enrich' THEN 90
        WHEN 'scan' THEN 85
        WHEN 'httpx' THEN 85
        WHEN 'http' THEN 85
        WHEN 'https' THEN 85
        WHEN 'dns' THEN 85
        WHEN 'dnsx' THEN 85
        WHEN 'tls' THEN 85
        WHEN 'tlsx' THEN 85
        WHEN 'naabu' THEN 85
        WHEN 'nmap' THEN 85
        WHEN 'nuclei' THEN 85
        WHEN 'katana' THEN 85
        WHEN 'ffuf' THEN 85
        WHEN 'subfinder' THEN 85
        WHEN 'gau' THEN 85
        WHEN 'fingerprintx' THEN 85
        WHEN 'traffic' THEN 75
        WHEN 'agent' THEN 70
        WHEN 'collector' THEN 65
        WHEN 'collection_plugin' THEN 65
        WHEN 'fofa' THEN 40
        WHEN 'hunter' THEN 38
        WHEN 'appstore' THEN 36
        WHEN 'scopesentry' THEN 35
        WHEN 'icp' THEN 34
        WHEN 'import' THEN 30
        WHEN 'ct' THEN 25
        WHEN 'passive_dns' THEN 24
        WHEN 'system' THEN 20
        WHEN 'legacy' THEN 0
        WHEN '' THEN 0
        ELSE 50
    END
$$;

-- Services are keyed by (asset_id, ip, port, protocol); their source label was
-- missing, so a low-priority index row could overwrite a direct observation.
ALTER TABLE asset_services
    ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'enrich';

CREATE INDEX IF NOT EXISTS idx_asset_services_source
    ON asset_services (source);

