-- Append-only audit trail for each recalculation of a derived entry score.
CREATE TABLE IF NOT EXISTS asset_entry_score_history (
    history_id BIGSERIAL PRIMARY KEY,
    -- Keep historical identifiers without cascading deletion from current rows.
    score_id BIGINT NOT NULL,
    asset_ref_id BIGINT NOT NULL,
    entry_kind TEXT NOT NULL CHECK (entry_kind IN ('asset','web_endpoint','network_service')),
    entry_key TEXT NOT NULL,
    snapshot_json JSONB NOT NULL,
    trigger_reason TEXT NOT NULL DEFAULT 'planner_recompute',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_asset_entry_score_history_lookup
    ON asset_entry_score_history(score_id, created_at DESC, history_id DESC);

CREATE OR REPLACE FUNCTION prevent_asset_priority_history_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'asset priority history is append-only';
END;
$$;

DROP TRIGGER IF EXISTS asset_entry_score_history_append_only ON asset_entry_score_history;
CREATE TRIGGER asset_entry_score_history_append_only
BEFORE UPDATE OR DELETE ON asset_entry_score_history
FOR EACH ROW EXECUTE FUNCTION prevent_asset_priority_history_mutation();
