ALTER TABLE runs DROP CONSTRAINT IF EXISTS runs_status_check;
ALTER TABLE runs ADD CONSTRAINT runs_status_check
    CHECK(status IN ('queued','running','completed','failed','waiting_clarification'));

ALTER TABLE runs DROP CONSTRAINT IF EXISTS runs_step_check;
ALTER TABLE runs ADD CONSTRAINT runs_step_check
    CHECK(step IN ('publish','precheck','novelty','finance','done'));

ALTER TABLE runs ADD COLUMN IF NOT EXISTS precheck jsonb;
ALTER TABLE runs ADD COLUMN IF NOT EXISTS precheck_ai_input jsonb;
ALTER TABLE runs ADD COLUMN IF NOT EXISTS precheck_context jsonb;
ALTER TABLE runs ADD COLUMN IF NOT EXISTS precheck_context_version text;
ALTER TABLE runs ADD COLUMN IF NOT EXISTS precheck_previous_task_id uuid REFERENCES runs(id);

UPDATE runs SET precheck_context_version = gen_random_uuid()::text
WHERE precheck_context_version IS NULL;
ALTER TABLE runs ALTER COLUMN precheck_context_version SET NOT NULL;
ALTER TABLE runs ALTER COLUMN precheck_context_version SET DEFAULT gen_random_uuid()::text;

CREATE INDEX IF NOT EXISTS runs_precheck_parent ON runs(precheck_previous_task_id)
    WHERE precheck_previous_task_id IS NOT NULL;
