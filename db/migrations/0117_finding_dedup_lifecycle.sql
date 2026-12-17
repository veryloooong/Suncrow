-- Explicitly forced findings remain independent across future dedup repair runs.
ALTER TABLE findings
    ADD COLUMN IF NOT EXISTS dedup_bypass BOOLEAN NOT NULL DEFAULT FALSE;
