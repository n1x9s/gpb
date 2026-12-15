CREATE TABLE directions (
    name text PRIMARY KEY, code text UNIQUE NOT NULL, lead text NOT NULL,
    active boolean NOT NULL, revision bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX direction_name_folded ON directions(lower(name));
CREATE UNIQUE INDEX direction_code_folded ON directions(lower(code));

-- Append-only corrections retain their original task, source and author.
CREATE TABLE financial_plans (
    run_id uuid NOT NULL REFERENCES runs(id), revision bigint NOT NULL,
    actor text NOT NULL, payload jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, revision)
);
CREATE VIEW approved_manual_runs AS
SELECT i.id, r.id AS run_id
FROM initiatives i
JOIN runs r ON r.id=i.current_task_id AND r.version_id=i.current_version_id
JOIN reviews v ON v.run_id=r.id AND v.review_mode='manual_without_ai' AND v.decision='approved'
WHERE r.status='manual_reviewed'
AND coalesce(r.card->>'title','')=i.title
AND coalesce(r.card->>'description','')=i.description
AND coalesce(r.card->>'department','')=i.department
AND coalesce(r.card->>'stage','')=i.stage
AND coalesce(r.card->>'process','')=i.process
AND coalesce(r.card->>'expected_outcome','')=i.expected_outcome;

CREATE VIEW current_financial_plans AS
SELECT a.id, p.payload FROM approved_manual_runs a
JOIN LATERAL (
    SELECT payload FROM financial_plans WHERE run_id=a.run_id ORDER BY revision DESC LIMIT 1
) p ON true;
