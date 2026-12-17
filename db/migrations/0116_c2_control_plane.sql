-- C2 control plane: listener lifecycle and company-scoped payload catalog.
--
-- Sliver remains the execution engine, but Suncrow now owns the operator
-- workflow around it: start/stop listeners, generate/store/download/delete
-- payloads, and record every operation in audit_events. Payload binaries are
-- stored as content-addressed blobs outside PostgreSQL.

ALTER TABLE c2_listeners
    ADD COLUMN IF NOT EXISTS host TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS label TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS started_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS stopped_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS stopped_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS spec JSONB NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE c2_listeners DROP CONSTRAINT IF EXISTS c2_listeners_status_check;
ALTER TABLE c2_listeners
    ADD CONSTRAINT c2_listeners_status_check
    CHECK (status IN ('online','stale','stopped'));

CREATE TABLE IF NOT EXISTS c2_payloads (
    id                       BIGSERIAL PRIMARY KEY,
    company_id               BIGINT NOT NULL REFERENCES companies(id) ON DELETE RESTRICT,
    provider_id              BIGINT NOT NULL REFERENCES c2_providers(id) ON DELETE CASCADE,
    listener_id              BIGINT REFERENCES c2_listeners(id) ON DELETE SET NULL,
    name                     TEXT NOT NULL,
    implant_build_id         TEXT NOT NULL DEFAULT '',
    filename                 TEXT NOT NULL,
    format                   TEXT NOT NULL,
    os                       TEXT NOT NULL,
    arch                     TEXT NOT NULL,
    is_beacon                BOOLEAN NOT NULL DEFAULT TRUE,
    beacon_interval_seconds  INT NOT NULL DEFAULT 0 CHECK (beacon_interval_seconds >= 0),
    beacon_jitter_percent    INT NOT NULL DEFAULT 0 CHECK (beacon_jitter_percent BETWEEN 0 AND 100),
    c2_url                   TEXT NOT NULL,
    size_bytes               BIGINT NOT NULL CHECK (size_bytes > 0),
    sha256                   TEXT NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    storage_uri              TEXT NOT NULL,
    config                   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by               TEXT NOT NULL DEFAULT '',
    created_by_user_id       BIGINT REFERENCES users(id) ON DELETE SET NULL,
    source                   TEXT NOT NULL DEFAULT 'human' CHECK (source IN ('human','ai')),
    task_id                  BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at               TIMESTAMPTZ,
    deleted_by               TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS c2_payloads_provider_name_active_uq
    ON c2_payloads (provider_id, lower(name))
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS c2_payloads_company_created
    ON c2_payloads (company_id, created_at DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS c2_payloads_provider_created
    ON c2_payloads (provider_id, created_at DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS c2_payloads_sha256
    ON c2_payloads (sha256);

DROP TRIGGER IF EXISTS trg_c2_payloads_upd ON c2_payloads;
CREATE TRIGGER trg_c2_payloads_upd BEFORE UPDATE ON c2_payloads
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
