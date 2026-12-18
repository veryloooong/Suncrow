-- Semantic finding deduplication cases.
--
-- findings.dedup_key remains the conservative same-signature fingerprint guard.
-- A finding case groups findings that a human or agent has semantically judged
-- to share a root cause, without deleting, mutating or flattening the original
-- findings (their severity, status, evidence and traffic bindings stay intact).
-- Each finding belongs to at most one case. A manually detached pair becomes a
-- permanent blocker for later automatic/agent merges in the same task.
CREATE TABLE IF NOT EXISTS finding_cases (
    id             BIGSERIAL PRIMARY KEY,
    task_id        BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    title          TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',
    severity       TEXT NOT NULL DEFAULT '',
    report         TEXT NOT NULL DEFAULT '',
    report_version BIGINT NOT NULL DEFAULT 1,
    state          TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active','dissolved')),
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_finding_cases_task ON finding_cases(task_id, state, id DESC);

CREATE TABLE IF NOT EXISTS finding_case_members (
    case_id    BIGINT NOT NULL REFERENCES finding_cases(id) ON DELETE CASCADE,
    finding_id BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    added_by   TEXT NOT NULL DEFAULT '',
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (case_id, finding_id),
    UNIQUE (finding_id)
);
CREATE INDEX IF NOT EXISTS idx_finding_case_members_case ON finding_case_members(case_id, finding_id);

CREATE TABLE IF NOT EXISTS finding_case_blocks (
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    finding_a   BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    finding_b   BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    reason      TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, finding_a, finding_b),
    CHECK (finding_a < finding_b)
);

CREATE TABLE IF NOT EXISTS finding_case_events (
    id         BIGSERIAL PRIMARY KEY,
    case_id    BIGINT NOT NULL REFERENCES finding_cases(id) ON DELETE CASCADE,
    task_id    BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    actor      TEXT NOT NULL DEFAULT '',
    detail     JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_finding_case_events_case ON finding_case_events(case_id, id);

CREATE TABLE IF NOT EXISTS finding_case_reviews (
    id                  BIGSERIAL PRIMARY KEY,
    case_id             BIGINT NOT NULL REFERENCES finding_cases(id) ON DELETE CASCADE,
    task_id             BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    finding_id          BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    decision            TEXT NOT NULL CHECK (decision IN ('merged','independent')),
    reason              TEXT NOT NULL DEFAULT '',
    root_cause_evidence TEXT NOT NULL DEFAULT '',
    reviewer            TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_finding_case_reviews_case ON finding_case_reviews(case_id, id);
