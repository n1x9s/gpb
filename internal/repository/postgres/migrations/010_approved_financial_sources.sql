-- Reviews are append-only. Check the last decision before filtering by outcome,
-- otherwise a return for changes would leave an earlier approval active.
CREATE INDEX reviews_run_revision ON reviews(run_id, revision DESC);

CREATE VIEW current_financial_sources AS
SELECT i.id, r.id AS run_id, r.status, r.precheck->'imported' AS imported,
       r.precheck->'estimates' AS estimates
FROM initiatives i
JOIN runs r ON r.id=i.current_task_id AND r.version_id=i.current_version_id
            AND r.initiative_id=i.id
LEFT JOIN LATERAL (
    SELECT v.decision, v.review_mode
    FROM reviews v
    WHERE v.run_id=r.id AND v.version_id=r.version_id AND v.initiative_id=i.id
    ORDER BY v.revision DESC LIMIT 1
) latest ON true
WHERE r.precheck->>'status'='ready_for_ai'
  AND coalesce(r.card->>'title','')=i.title
  AND coalesce(r.card->>'description','')=i.description
  AND coalesce(r.card->>'department','')=i.department
  AND coalesce(r.card->>'stage','')=i.stage
  AND coalesce(r.card->>'process','')=i.process
  AND coalesce(r.card->>'expected_outcome','')=i.expected_outcome
  AND (
    -- The reviewer needs a preview while a manual decision is pending.
    (r.status='waiting_manual_review' AND r.step='manual_review')
    OR (r.step='done' AND latest.decision='approved' AND (
        (r.status='manual_reviewed' AND latest.review_mode='manual_without_ai')
        OR (r.status='completed' AND latest.review_mode='ai'
            AND r.block_reason IS NULL
            AND r.finance->>'status' IN ('verified','verification_error','insufficient_data'))
    ))
  );

-- Quarter plans remain manual-only. This also keeps stale plans out of filters.
CREATE OR REPLACE VIEW approved_manual_runs AS
SELECT id,run_id FROM current_financial_sources WHERE status='manual_reviewed';

CREATE OR REPLACE VIEW current_financial_plans AS
SELECT a.id,p.payload FROM current_financial_sources a
JOIN LATERAL (
    SELECT payload FROM financial_plans WHERE run_id=a.run_id ORDER BY revision DESC LIMIT 1
) p ON true
WHERE a.status='manual_reviewed' AND a.imported->0 IS NULL AND a.estimates->0 IS NULL;
