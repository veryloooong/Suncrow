-- Unified asset ingest pipeline: batch idempotency, immutable identifiers,
-- evidence candidates, field-level claims and complete-snapshot manifests.
--
-- This migration is additive. Existing resource-plane tables and read models
-- keep their primary keys and semantics. Cloud writes are guarded so new rows
-- always belong to a real company; existing rows are never rewritten here.

ALTER TABLE asset_refs ADD COLUMN IF NOT EXISTS identity_level TEXT NOT NULL DEFAULT 'corroborated';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_asset_refs_identity_level'
          AND conrelid = 'asset_refs'::regclass
    ) THEN
        ALTER TABLE asset_refs
            ADD CONSTRAINT ck_asset_refs_identity_level
            CHECK (identity_level IN ('stable', 'corroborated', 'locator'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_asset_refs_identity_level
    ON asset_refs(owner_scope_id, plane, identity_level);

CREATE TABLE IF NOT EXISTS asset_candidates (
    id                BIGSERIAL PRIMARY KEY,
    owner_scope_id    BIGINT NOT NULL REFERENCES asset_owner_scopes(id) ON DELETE CASCADE,
    plane             TEXT NOT NULL CHECK (plane IN ('external', 'intranet', 'cloud')),
    kind              TEXT NOT NULL,
    candidate_key     TEXT NOT NULL,
    payload           JSONB NOT NULL DEFAULT '{}',
    evidence          JSONB NOT NULL DEFAULT '{}',
    confidence        DOUBLE PRECISION NOT NULL DEFAULT 0.5 CHECK (confidence >= 0 AND confidence <= 1),
    source_kind       TEXT NOT NULL DEFAULT '',
    source_id         TEXT NOT NULL DEFAULT '',
    state             TEXT NOT NULL DEFAULT 'pending'
                      CHECK (state IN ('pending', 'promoted', 'merged', 'rejected', 'superseded')),
    resolved_ref_id   BIGINT REFERENCES asset_refs(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_scope_id, plane, kind, candidate_key, source_kind, source_id)
);

CREATE INDEX IF NOT EXISTS idx_asset_candidates_scope_state
    ON asset_candidates(owner_scope_id, plane, kind, state, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_asset_candidates_source
    ON asset_candidates(owner_scope_id, source_kind, source_id);

CREATE TABLE IF NOT EXISTS asset_ingest_snapshots (
    id                BIGSERIAL PRIMARY KEY,
    owner_scope_id    BIGINT NOT NULL REFERENCES asset_owner_scopes(id) ON DELETE CASCADE,
    plane             TEXT NOT NULL CHECK (plane IN ('external', 'intranet', 'cloud')),
    source_kind       TEXT NOT NULL,
    source_id         TEXT NOT NULL DEFAULT '',
    snapshot_key      TEXT NOT NULL,
    started_at        TIMESTAMPTZ NOT NULL,
    chunk_count       INTEGER NOT NULL CHECK (chunk_count > 0),
    stale_kinds       TEXT[] NOT NULL DEFAULT '{}',
    manifest_hash     TEXT NOT NULL,
    status            TEXT NOT NULL DEFAULT 'open'
                      CHECK (status IN ('open', 'completed', 'aborted', 'expired', 'superseded')),
    accepted_chunks   INTEGER NOT NULL DEFAULT 0,
    summary           JSONB NOT NULL DEFAULT '{}',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at      TIMESTAMPTZ,
    UNIQUE (owner_scope_id, plane, source_kind, source_id, snapshot_key)
);

CREATE INDEX IF NOT EXISTS idx_asset_ingest_snapshots_status
    ON asset_ingest_snapshots(owner_scope_id, plane, status, created_at);
CREATE INDEX IF NOT EXISTS idx_asset_ingest_snapshots_source
    ON asset_ingest_snapshots(owner_scope_id, plane, source_kind, source_id, started_at DESC);

CREATE TABLE IF NOT EXISTS asset_ingest_batches (
    id                BIGSERIAL PRIMARY KEY,
    owner_scope_id    BIGINT NOT NULL REFERENCES asset_owner_scopes(id) ON DELETE CASCADE,
    plane             TEXT NOT NULL CHECK (plane IN ('external', 'intranet', 'cloud')),
    source_kind       TEXT NOT NULL,
    source_id         TEXT NOT NULL DEFAULT '',
    actor_kind        TEXT NOT NULL DEFAULT '',
    actor_id          TEXT NOT NULL DEFAULT '',
    task_id           BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    job_id            BIGINT,
    run_id            BIGINT,
    snapshot_id       BIGINT REFERENCES asset_ingest_snapshots(id) ON DELETE SET NULL,
    chunk_index       INTEGER,
    snapshot_final    BOOLEAN NOT NULL DEFAULT FALSE,
    mode              TEXT NOT NULL CHECK (mode IN ('observation', 'delta', 'full_snapshot')),
    idempotency_key   TEXT NOT NULL DEFAULT '',
    payload_sha256    TEXT NOT NULL,
    on_error          TEXT NOT NULL DEFAULT 'continue' CHECK (on_error IN ('continue', 'abort')),
    item_count        INTEGER NOT NULL DEFAULT 0,
    status            TEXT NOT NULL DEFAULT 'processing'
                      CHECK (status IN ('processing', 'completed', 'partial', 'failed')),
    summary           JSONB NOT NULL DEFAULT '{}',
    result            JSONB NOT NULL DEFAULT '{}',
    error             TEXT NOT NULL DEFAULT '',
    started_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    committed_at      TIMESTAMPTZ,
    finished_at       TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_ingest_batches_idempotency
    ON asset_ingest_batches(owner_scope_id, plane, source_kind, source_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_ingest_batches_snapshot_chunk
    ON asset_ingest_batches(snapshot_id, chunk_index)
    WHERE snapshot_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_asset_ingest_batches_scope_time
    ON asset_ingest_batches(owner_scope_id, plane, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_asset_ingest_batches_status
    ON asset_ingest_batches(status, started_at DESC);

CREATE TABLE IF NOT EXISTS asset_ingest_items (
    id                BIGSERIAL PRIMARY KEY,
    batch_id          BIGINT NOT NULL REFERENCES asset_ingest_batches(id) ON DELETE CASCADE,
    ordinal           INTEGER NOT NULL,
    item_hash         TEXT NOT NULL,
    plane             TEXT NOT NULL,
    kind              TEXT NOT NULL,
    outcome           TEXT NOT NULL,
    asset_ref_id      BIGINT REFERENCES asset_refs(id) ON DELETE SET NULL,
    candidate_id      BIGINT REFERENCES asset_candidates(id) ON DELETE SET NULL,
    warnings          JSONB NOT NULL DEFAULT '[]',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (batch_id, ordinal)
);

CREATE INDEX IF NOT EXISTS idx_asset_ingest_items_hash
    ON asset_ingest_items(item_hash);
CREATE INDEX IF NOT EXISTS idx_asset_ingest_items_ref
    ON asset_ingest_items(asset_ref_id) WHERE asset_ref_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_asset_ingest_items_candidate
    ON asset_ingest_items(candidate_id) WHERE candidate_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS asset_identifiers (
    id                BIGSERIAL PRIMARY KEY,
    owner_scope_id    BIGINT NOT NULL REFERENCES asset_owner_scopes(id) ON DELETE CASCADE,
    asset_ref_id      BIGINT NOT NULL REFERENCES asset_refs(id) ON DELETE CASCADE,
    plane             TEXT NOT NULL CHECK (plane IN ('external', 'intranet', 'cloud')),
    kind              TEXT NOT NULL,
    namespace         TEXT NOT NULL,
    scope_key         TEXT NOT NULL DEFAULT '',
    value_key         TEXT NOT NULL,
    strength          TEXT NOT NULL CHECK (strength IN ('stable', 'corroborated', 'locator')),
    source_kind       TEXT NOT NULL DEFAULT '',
    source_id         TEXT NOT NULL DEFAULT '',
    confidence        DOUBLE PRECISION NOT NULL DEFAULT 1.0 CHECK (confidence >= 0 AND confidence <= 1),
    valid_from        TIMESTAMPTZ,
    valid_to          TIMESTAMPTZ,
    first_seen        TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    status            TEXT NOT NULL DEFAULT 'active'
                      CHECK (status IN ('active', 'superseded', 'conflict', 'retired'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_identifiers_stable
    ON asset_identifiers(owner_scope_id, plane, kind, namespace, scope_key, value_key)
    WHERE strength = 'stable' AND status = 'active';
CREATE INDEX IF NOT EXISTS idx_asset_identifiers_lookup
    ON asset_identifiers(owner_scope_id, plane, kind, namespace, scope_key, value_key)
    WHERE status = 'active';
CREATE INDEX IF NOT EXISTS idx_asset_identifiers_ref
    ON asset_identifiers(asset_ref_id);

CREATE TABLE IF NOT EXISTS asset_field_claims (
    owner_scope_id    BIGINT NOT NULL REFERENCES asset_owner_scopes(id) ON DELETE CASCADE,
    asset_ref_id      BIGINT NOT NULL REFERENCES asset_refs(id) ON DELETE CASCADE,
    field_key         TEXT NOT NULL,
    source_kind       TEXT NOT NULL,
    source_id         TEXT NOT NULL DEFAULT '',
    method            TEXT NOT NULL DEFAULT '',
    priority          SMALLINT NOT NULL DEFAULT 0 CHECK (priority >= 0 AND priority <= 100),
    field_policy      TEXT NOT NULL DEFAULT 'scalar'
                      CHECK (field_policy IN ('scalar', 'set_union', 'snapshot_set', 'immutable')),
    confidence        DOUBLE PRECISION NOT NULL DEFAULT 1.0 CHECK (confidence >= 0 AND confidence <= 1),
    value             JSONB NOT NULL DEFAULT 'null',
    observed_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (asset_ref_id, field_key, source_kind, source_id)
);

CREATE INDEX IF NOT EXISTS idx_asset_field_claims_scope_ref
    ON asset_field_claims(owner_scope_id, asset_ref_id);
CREATE INDEX IF NOT EXISTS idx_asset_field_claims_field
    ON asset_field_claims(asset_ref_id, field_key);

-- Cloud objects follow the same enterprise-binding rule as intranet objects.
-- Triggers apply to new writes only, so historical unassigned cloud rows (if
-- any) are left untouched for explicit operator reassignment.
ALTER TABLE cloud_tenants
    DROP CONSTRAINT IF EXISTS cloud_tenants_sync_status_check;
ALTER TABLE cloud_tenants
    ADD CONSTRAINT cloud_tenants_sync_status_check
    CHECK (sync_status IN ('ready', 'syncing', 'stale', 'error', 'configured_not_synced', 'deleted'));

CREATE OR REPLACE FUNCTION require_company_for_cloud_scope() RETURNS TRIGGER AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'cloud assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION require_company_for_cloud_ref() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.plane = 'cloud' AND NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'cloud assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DO $$
DECLARE
    tbl TEXT;
    has_owner BOOLEAN;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'cloud_tenants', 'cloud_identities', 'cloud_applications', 'cloud_devices',
        'cloud_pim_assignments', 'cloud_conditional_access_policies',
        'cloud_rbac_assignments', 'cloud_app_permission_grants',
        'cloud_federation_configs', 'cloud_external_tenants', 'cloud_intune_records'
    ]
    LOOP
        SELECT EXISTS (
            SELECT 1 FROM information_schema.columns
            WHERE table_schema = current_schema()
              AND table_name = tbl
              AND column_name = 'owner_scope_id'
        ) INTO has_owner;
        IF NOT has_owner THEN
            CONTINUE;
        END IF;
        EXECUTE format('DROP TRIGGER IF EXISTS trg_%I_cloud_company_binding ON %I', tbl, tbl);
        EXECUTE format(
            'CREATE TRIGGER trg_%I_cloud_company_binding BEFORE INSERT OR UPDATE OF owner_scope_id ON %I FOR EACH ROW EXECUTE FUNCTION require_company_for_cloud_scope()',
            tbl, tbl);
    END LOOP;
END $$;

DROP TRIGGER IF EXISTS trg_asset_refs_cloud_company_binding ON asset_refs;
CREATE TRIGGER trg_asset_refs_cloud_company_binding
    BEFORE INSERT OR UPDATE OF owner_scope_id, plane ON asset_refs
    FOR EACH ROW EXECUTE FUNCTION require_company_for_cloud_ref();

-- /api/scan/import compatibility extension: keep the original audit record
-- while recording which resource plane and network scope the file targeted.
ALTER TABLE scan_imports ADD COLUMN IF NOT EXISTS asset_plane TEXT NOT NULL DEFAULT 'external';
ALTER TABLE scan_imports ADD COLUMN IF NOT EXISTS network_scope_id BIGINT REFERENCES network_scopes(id) ON DELETE SET NULL;
ALTER TABLE scan_imports ADD COLUMN IF NOT EXISTS idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE scan_imports ADD COLUMN IF NOT EXISTS ingest_summary JSONB NOT NULL DEFAULT '{}';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_scan_imports_asset_plane'
          AND conrelid = 'scan_imports'::regclass
    ) THEN
        ALTER TABLE scan_imports
            ADD CONSTRAINT ck_scan_imports_asset_plane
            CHECK (asset_plane IN ('external', 'intranet', 'cloud'));
    END IF;
END $$;

ALTER TABLE scan_import_items ADD COLUMN IF NOT EXISTS asset_ref_id BIGINT REFERENCES asset_refs(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_scan_import_items_ref
    ON scan_import_items(asset_ref_id)
    WHERE asset_ref_id IS NOT NULL;

DROP INDEX IF EXISTS uq_scan_imports_file;
CREATE UNIQUE INDEX IF NOT EXISTS uq_scan_imports_file
    ON scan_imports (
        sha256,
        COALESCE(company_id, 0),
        COALESCE(task_id, 0),
        source_kind,
        asset_plane,
        COALESCE(network_scope_id, 0)
    );

