-- Built-in task category identity and automatic classification metadata.
-- Existing non-empty category assignments become manual; NULL stays uncategorized.

ALTER TABLE task_categories ADD COLUMN IF NOT EXISTS system_key TEXT;
ALTER TABLE task_categories ADD COLUMN IF NOT EXISTS is_system BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE task_categories ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX IF NOT EXISTS uq_task_categories_system_key ON task_categories(system_key)
    WHERE system_key IS NOT NULL;

ALTER TABLE tasks ADD COLUMN IF NOT EXISTS category_source TEXT NOT NULL DEFAULT 'uncategorized';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS category_confidence DOUBLE PRECISION;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS category_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS category_classifier_version TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS category_classified_at TIMESTAMPTZ;

UPDATE tasks
SET category_source = 'manual'
WHERE category_id IS NOT NULL AND category_source = 'uncategorized';
