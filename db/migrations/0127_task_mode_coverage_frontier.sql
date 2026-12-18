-- Task mode (default goal) and the coverage frontier.
--
-- task_mode=coverage adds an operator-visible completion gate: prove_goal and
-- goal_met are refused while an operator-approved scope cell is still untested
-- or running, unless the operator explicitly waives it with a reason. task_mode
-- defaults to goal so existing tasks keep their exact behavior.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS task_mode TEXT NOT NULL DEFAULT 'goal';
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'tasks'::regclass AND conname = 'ck_tasks_task_mode'
    ) THEN
        ALTER TABLE tasks ADD CONSTRAINT ck_tasks_task_mode
            CHECK (task_mode IN ('goal', 'coverage'));
    END IF;
END $$;

-- One frontier cell is (task, surface, risk_area, actor). Surfaces are seeded
-- only from operator-approved task_scope rows and frozen company egress; auto
-- scope rows derived from target responses never widen the frontier.
CREATE TABLE IF NOT EXISTS coverage_frontier (
    id          BIGSERIAL PRIMARY KEY,
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    surface     TEXT NOT NULL,
    risk_area   TEXT NOT NULL,
    actor       TEXT NOT NULL DEFAULT '*',
    state       TEXT NOT NULL DEFAULT 'untested'
                CHECK (state IN ('untested','running','verified_clean','vulnerable','waived','out_of_scope')),
    reason      TEXT NOT NULL DEFAULT '',
    updated_by  TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, surface, risk_area, actor)
);
CREATE INDEX IF NOT EXISTS idx_coverage_frontier_task_state ON coverage_frontier(task_id, state, risk_area, surface);

-- Append-only audit trail of every frontier state change (ledger sync, waiver,
-- manual update). It is the audit record required for operator waivers.
CREATE TABLE IF NOT EXISTS coverage_frontier_history (
    id          BIGSERIAL PRIMARY KEY,
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    cell_id     BIGINT NOT NULL REFERENCES coverage_frontier(id) ON DELETE CASCADE,
    surface     TEXT NOT NULL,
    risk_area   TEXT NOT NULL,
    actor       TEXT NOT NULL DEFAULT '*',
    old_state   TEXT NOT NULL,
    new_state   TEXT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    changed_by  TEXT NOT NULL DEFAULT '',
    changed_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_coverage_frontier_history_task ON coverage_frontier_history(task_id, id);
CREATE INDEX IF NOT EXISTS idx_coverage_frontier_history_cell ON coverage_frontier_history(cell_id, id);
