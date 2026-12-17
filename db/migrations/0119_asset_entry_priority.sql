-- Latest explainable priority snapshot per external asset entry.
-- Authorization and task-specific selection remain request-time decisions.
CREATE TABLE IF NOT EXISTS asset_entry_scores (
    score_id              BIGSERIAL PRIMARY KEY,
    asset_ref_id          BIGINT NOT NULL REFERENCES asset_refs(id) ON DELETE CASCADE,
    entry_kind            TEXT NOT NULL CHECK (entry_kind IN ('asset','web_endpoint','network_service')),
    entry_key             TEXT NOT NULL,
    priority_score        DOUBLE PRECISION CHECK (priority_score IS NULL OR priority_score BETWEEN 0 AND 100),
    priority_band         TEXT NOT NULL CHECK (priority_band IN ('critical','high','normal','low','insufficient_data')),
    confidence            DOUBLE PRECISION CHECK (confidence IS NULL OR confidence BETWEEN 0 AND 100),
    profile_completeness  DOUBLE PRECISION CHECK (profile_completeness IS NULL OR profile_completeness BETWEEN 0 AND 100),
    profile_status        TEXT NOT NULL DEFAULT 'incomplete'
                          CHECK (profile_status IN ('current','stale','not_applicable','incomplete')),
    score_status          TEXT NOT NULL DEFAULT 'current'
                          CHECK (score_status IN ('current','stale','recompute_pending','error')),
    components_json       JSONB NOT NULL DEFAULT '{}',
    reasons_json          JSONB NOT NULL DEFAULT '[]',
    missing_data_json     JSONB NOT NULL DEFAULT '[]',
    model_version         TEXT NOT NULL,
    profile_model_version TEXT NOT NULL,
    evidence_updated_at   TIMESTAMPTZ,
    scored_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (asset_ref_id, entry_kind, entry_key)
);

CREATE INDEX IF NOT EXISTS idx_asset_entry_scores_rank
    ON asset_entry_scores(priority_score DESC NULLS LAST, scored_at DESC);
CREATE INDEX IF NOT EXISTS idx_asset_entry_scores_band
    ON asset_entry_scores(priority_band, scored_at DESC);
