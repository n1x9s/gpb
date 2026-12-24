ALTER TABLE effect_periods ADD COLUMN effect_kind text CHECK (effect_kind IN ('forecast','actual'));
CREATE OR REPLACE VIEW pending_effect_year AS
 SELECT i.id,r.id AS run_id,y.effect_year,y.effect_kind
 FROM initiatives i JOIN runs r ON r.id=i.current_task_id AND r.version_id=i.current_version_id AND r.initiative_id=i.id
 LEFT JOIN LATERAL (SELECT effect_year,effect_kind FROM effect_periods WHERE run_id=r.id ORDER BY revision DESC LIMIT 1) y ON true
 WHERE r.status IN ('completed','manual_reviewed','waiting_manual_review')
 AND r.precheck->>'status'='ready_for_ai'
 AND r.precheck->'imported'->0 IS NOT NULL AND r.precheck->'imported'->1 IS NULL
 AND coalesce(r.precheck#>>'{imported,0,period}','') ~ '^(|Период не указан|19[0-9]{2}|20[0-9]{2}|21[0-9]{2}|2200)$'
 AND NOT EXISTS (SELECT 1 FROM unnest(ARRAY['title','description','department','stage','process','expected_outcome']) f
 WHERE coalesce(r.card->>f,'')<>coalesce(to_jsonb(i)->>f,''));
