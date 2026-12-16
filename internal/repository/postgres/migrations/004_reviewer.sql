ALTER TABLE initiatives ADD COLUMN IF NOT EXISTS reviewer_id text NOT NULL DEFAULT '';
ALTER TABLE reviews ADD COLUMN IF NOT EXISTS review_mode text NOT NULL DEFAULT 'ai';
ALTER TABLE runs DROP CONSTRAINT IF EXISTS runs_status_check;
ALTER TABLE runs ADD CONSTRAINT runs_status_check CHECK (status IN ('queued','running','completed','failed','waiting_clarification','waiting_manual_review','manual_reviewed'));
ALTER TABLE runs DROP CONSTRAINT IF EXISTS runs_step_check;
ALTER TABLE runs ADD CONSTRAINT runs_step_check CHECK (step IN ('publish','precheck','novelty','finance','manual_review','done'));

-- Preserve every existing view column in order, and append the new column.
CREATE OR REPLACE VIEW registry_cards AS SELECT
 i.id, i.external_id, i.title, i.description, i.department, i.stage, i.process,
 i.expected_outcome, i.created_by, i.source, i.revision, i.current_version_id,
 i.current_task_id, i.created_at, i.updated_at,
 t.status AS processing_status, t.step AS current_step, t.novelty->>'status' AS novelty_status,
 t.finance->>'status' AS current_finance_status, t.block_reason, t.error_code,
 last_result.finance->>'status' AS validation_status, last_result.id AS validation_task_id,
 last_result.finance->'amount' AS amount,
 last_result.finance->>'source' AS validation_source, t.novelty->>'source' AS novelty_source,
 i.reviewer_id
 FROM initiatives i LEFT JOIN runs t ON t.id=i.current_task_id
 LEFT JOIN LATERAL (SELECT r.id,r.finance FROM runs r JOIN file_versions v ON v.id=r.version_id
 WHERE r.initiative_id=i.id AND r.finance IS NOT NULL AND v.version_no IS NOT NULL
 ORDER BY v.version_no DESC,r.created_at DESC,r.id DESC LIMIT 1) last_result ON true;
