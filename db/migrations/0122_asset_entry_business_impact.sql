-- Operator supplied business impact is separate from technical evidence and
-- carries its own append-only audit trail.
CREATE TABLE IF NOT EXISTS asset_entry_business_impact (
    score_id BIGINT PRIMARY KEY REFERENCES asset_entry_scores(score_id) ON DELETE CASCADE,
    rating SMALLINT NOT NULL CHECK (rating BETWEEN 1 AND 5),
    rationale TEXT NOT NULL DEFAULT '',
    actor_user_id BIGINT,
    actor_name TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_entry_business_impact_history (
    history_id BIGSERIAL PRIMARY KEY,
    score_id BIGINT NOT NULL,
    rating SMALLINT NOT NULL CHECK (rating BETWEEN 1 AND 5),
    rationale TEXT NOT NULL DEFAULT '',
    actor_user_id BIGINT,
    actor_name TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_asset_entry_business_impact_history
    ON asset_entry_business_impact_history(score_id, created_at DESC, history_id DESC);

DROP TRIGGER IF EXISTS asset_entry_business_impact_history_append_only ON asset_entry_business_impact_history;
CREATE TRIGGER asset_entry_business_impact_history_append_only
BEFORE UPDATE OR DELETE ON asset_entry_business_impact_history
FOR EACH ROW EXECUTE FUNCTION prevent_asset_priority_history_mutation();
