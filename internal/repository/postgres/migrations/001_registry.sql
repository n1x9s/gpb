CREATE TABLE IF NOT EXISTS initiatives (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), external_id text UNIQUE, title text NOT NULL,
 description text NOT NULL, department text NOT NULL, stage text NOT NULL CHECK (stage IN ('idea','pilot','implemented')),
 process text NOT NULL DEFAULT '', expected_outcome text NOT NULL DEFAULT '', created_by text NOT NULL,
 source text NOT NULL DEFAULT 'service', revision bigint NOT NULL DEFAULT 0,
 current_version_id uuid, current_task_id uuid, created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS file_versions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), initiative_id uuid NOT NULL REFERENCES initiatives,
 base_version_id uuid, version_no int, filename text NOT NULL, size_bytes int NOT NULL,
 sha256 text NOT NULL, uploaded_by text NOT NULL, storage_key text NOT NULL UNIQUE,
 publication_status text NOT NULL DEFAULT 'pending', workbook jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), published_at timestamptz,
 UNIQUE(initiative_id,id), UNIQUE(initiative_id,version_no),
 FOREIGN KEY (initiative_id,base_version_id) REFERENCES file_versions(initiative_id,id)
);
CREATE TABLE IF NOT EXISTS file_payloads (version_id uuid PRIMARY KEY REFERENCES file_versions, content bytea NOT NULL);
CREATE TABLE IF NOT EXISTS runs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), initiative_id uuid NOT NULL REFERENCES initiatives,
 version_id uuid NOT NULL, requested_by text NOT NULL, card jsonb NOT NULL, candidates jsonb NOT NULL,
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','completed','failed')),
 step text NOT NULL CHECK(step IN ('publish','novelty','finance','done')), attempt int NOT NULL DEFAULT 0,
 available_at timestamptz NOT NULL DEFAULT now(), lease_token uuid, lease_until timestamptz,
 novelty jsonb, finance jsonb, block_reason text, error_code text, error_message text,
 created_at timestamptz NOT NULL DEFAULT now(), finished_at timestamptz,
 UNIQUE(initiative_id,version_id,id), FOREIGN KEY(initiative_id,version_id) REFERENCES file_versions(initiative_id,id)
);
CREATE INDEX IF NOT EXISTS runs_queue ON runs(available_at,created_at) WHERE status IN ('queued','running');
CREATE INDEX IF NOT EXISTS runs_results ON runs(initiative_id,created_at DESC) WHERE finance IS NOT NULL;
CREATE INDEX IF NOT EXISTS file_versions_history ON file_versions(initiative_id,created_at DESC);
CREATE TABLE IF NOT EXISTS checkpoints (
 run_id uuid NOT NULL REFERENCES runs, step text NOT NULL, data jsonb NOT NULL, finished_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(run_id,step)
);
CREATE TABLE IF NOT EXISTS reviews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), initiative_id uuid NOT NULL, version_id uuid NOT NULL, run_id uuid NOT NULL,
 decision text NOT NULL CHECK(decision IN ('approved','changes_requested')), comment text NOT NULL, reviewer_id text NOT NULL,
 revision bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(initiative_id,revision),
 FOREIGN KEY(initiative_id,version_id,run_id) REFERENCES runs(initiative_id,version_id,id)
);
CREATE TABLE IF NOT EXISTS audit_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, initiative_id uuid REFERENCES initiatives, version_id uuid REFERENCES file_versions,
 run_id uuid REFERENCES runs, actor text NOT NULL, request_id text, event text NOT NULL, message text NOT NULL,
 details jsonb NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS audit_by_run ON audit_events(run_id,id);
CREATE INDEX IF NOT EXISTS audit_by_card ON audit_events(initiative_id,id);
CREATE TABLE IF NOT EXISTS idempotency_keys (
 actor text NOT NULL, operation text NOT NULL, key text NOT NULL, request_hash text NOT NULL,
 status int NOT NULL, response jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(actor,operation,key)
);
ALTER TABLE initiatives ADD CONSTRAINT current_version_owner FOREIGN KEY (id,current_version_id) REFERENCES file_versions(initiative_id,id);
ALTER TABLE initiatives ADD CONSTRAINT current_task_owner FOREIGN KEY (id,current_version_id,current_task_id) REFERENCES runs(initiative_id,version_id,id);
CREATE VIEW registry_cards AS SELECT i.*,t.status AS processing_status,t.step AS current_step,t.novelty->>'status' AS novelty_status,
 t.finance->>'status' AS current_finance_status,t.block_reason,t.error_code,
 last_result.finance->>'status' AS validation_status, last_result.id AS validation_task_id,
 last_result.finance->'amount' AS amount
 FROM initiatives i LEFT JOIN runs t ON t.id=i.current_task_id
 LEFT JOIN LATERAL (SELECT r.id,r.finance FROM runs r JOIN file_versions v ON v.id=r.version_id
 WHERE r.initiative_id=i.id AND r.finance IS NOT NULL AND v.version_no IS NOT NULL
 ORDER BY v.version_no DESC,r.created_at DESC,r.id DESC LIMIT 1) last_result ON true;
