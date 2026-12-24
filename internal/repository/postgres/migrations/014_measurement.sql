ALTER TABLE effect_periods ADD COLUMN measurement jsonb;
-- Keep historical rows unchanged. Require evidence for each new actual.
ALTER TABLE effect_periods ADD CONSTRAINT measurement_required CHECK (
 CASE WHEN effect_kind='actual' THEN coalesce(
 jsonb_typeof(measurement)='object' AND length(btrim(measurement->>'source')) BETWEEN 1 AND 500
 AND length(btrim(measurement->>'details')) BETWEEN 1 AND 2000
 AND jsonb_typeof(measurement->'kopecks')='number',false)
 ELSE measurement IS NULL END) NOT VALID;
CREATE OR REPLACE VIEW pending_effect_year AS
 SELECT i.id,r.id AS run_id,y.effect_year,y.effect_kind,y.measurement,
 CASE WHEN r.precheck->>'conditional_units' IS DISTINCT FROM 'true' THEN
 (r.precheck#>>'{imported,0,income}')::numeric + coalesce((r.precheck#>>'{imported,0,savings}')::numeric,0)
 - (r.precheck#>>'{imported,0,expense}')::numeric END AS net_kopecks
 FROM initiatives i JOIN runs r ON r.id=i.current_task_id AND r.version_id=i.current_version_id AND r.initiative_id=i.id
 LEFT JOIN LATERAL (SELECT effect_year,effect_kind,measurement FROM effect_periods WHERE run_id=r.id ORDER BY revision DESC LIMIT 1) y ON true
 WHERE r.status IN ('completed','manual_reviewed','waiting_manual_review')
 AND r.precheck->>'status'='ready_for_ai'
 AND r.precheck->'imported'->0 IS NOT NULL AND r.precheck->'imported'->1 IS NULL
 AND coalesce(r.precheck#>>'{imported,0,period}','') ~ '^(|Период не указан|19[0-9]{2}|20[0-9]{2}|21[0-9]{2}|2200)$'
 AND NOT EXISTS (SELECT 1 FROM unnest(ARRAY['title','description','department','stage','process','expected_outcome']) f
 WHERE coalesce(r.card->>f,'')<>coalesce(to_jsonb(i)->>f,''));
