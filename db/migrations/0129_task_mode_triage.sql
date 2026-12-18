-- task_mode=triage: a finding-triage task that reviews already-recorded
-- findings and groups same-root-cause findings into finding cases. It never
-- runs target exploration or goal decomposition.
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS ck_tasks_task_mode;
ALTER TABLE tasks ADD CONSTRAINT ck_tasks_task_mode
    CHECK (task_mode IN ('goal', 'coverage', 'triage'));
