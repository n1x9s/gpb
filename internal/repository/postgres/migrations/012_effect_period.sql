CREATE TABLE effect_periods (
 run_id uuid REFERENCES runs(id) NOT NULL,
 revision bigint NOT NULL, actor text NOT NULL,
 effect_year integer NOT NULL CHECK (effect_year BETWEEN 1900 AND 2200),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(run_id, revision)
);
-- One unresolved annual series only. Never relabel quarters or multi-period books.
CREATE VIEW pending_effect_year AS
 SELECT i.id,r.id AS run_id,y.effect_year
 FROM initiatives i JOIN runs r ON r.id=i.current_task_id AND r.version_id=i.current_version_id AND r.initiative_id=i.id
 LEFT JOIN LATERAL (SELECT effect_year FROM effect_periods WHERE run_id=r.id ORDER BY revision DESC LIMIT 1) y ON true
 WHERE r.status IN ('completed','manual_reviewed','waiting_manual_review')
 AND r.precheck->>'status'='ready_for_ai'
 AND r.precheck->'imported'->0 IS NOT NULL AND r.precheck->'imported'->1 IS NULL
 AND coalesce(r.precheck#>>'{imported,0,period}','') IN ('','Период не указан')
 AND NOT EXISTS (SELECT 1 FROM unnest(ARRAY['title','description','department','stage','process','expected_outcome']) f
 WHERE coalesce(r.card->>f,'')<>coalesce(to_jsonb(i)->>f,''));
CREATE OR REPLACE VIEW workbook_financial_rows AS
SELECT s.id,s.status,s.estimates,(
 SELECT jsonb_agg(row_data || jsonb_build_object('conditional_units',coalesce(r.precheck->'conditional_units'='true'::jsonb,false))
 || CASE WHEN y.effect_year IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('period',y.effect_year::text) END ORDER BY n)
 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(s.imported)='array' THEN s.imported ELSE '[]'::jsonb END)
 WITH ORDINALITY AS rows(row_data,n)
) AS imported,y.effect_year AS confirmed_year
FROM current_financial_sources s JOIN runs r ON r.id=s.run_id LEFT JOIN pending_effect_year y ON y.run_id=s.run_id;
