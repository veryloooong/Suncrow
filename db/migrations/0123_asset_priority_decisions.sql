-- Keep Planner decisions reviewable against the exact ranking evidence shown
-- at decision time. These records never change scope or authorize an action.
CREATE TABLE IF NOT EXISTS asset_priority_decisions (
    decision_id BIGSERIAL PRIMARY KEY,
    -- Intentionally no cascading foreign keys: the audit survives task, asset,
    -- and score cleanup just like score history.
    task_id BIGINT NOT NULL,
    score_id BIGINT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('selected','skipped','outside_queue')),
    reason TEXT NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 2000),
    action_id TEXT,
    snapshot_json JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_asset_priority_decisions_task_time
    ON asset_priority_decisions(task_id, created_at DESC, decision_id DESC);

CREATE OR REPLACE FUNCTION prevent_asset_priority_decision_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'asset priority decisions are append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS asset_priority_decisions_append_only ON asset_priority_decisions;
CREATE TRIGGER asset_priority_decisions_append_only
BEFORE UPDATE OR DELETE ON asset_priority_decisions
FOR EACH ROW EXECUTE FUNCTION prevent_asset_priority_decision_mutation();
