, year_scope AS (
    SELECT r.*, p.payload AS plan
    FROM registry r
    LEFT JOIN approved_manual_runs ar ON ar.id=r.id
    LEFT JOIN runs ir ON ir.id=ar.run_id
    LEFT JOIN current_financial_plans p ON p.id=r.id AND ir.precheck->'imported'->0 IS NULL AND ir.precheck->'estimates'->0 IS NULL
    WHERE ($8::boolean OR r.created_by=$9 OR ($10::boolean AND gpb_can_review($9,r.reviewer_id,r.department)))
      AND ($11::int=0 OR (p.payload->>'effect_year')::int=$11)
      AND ($12::int=0 OR (p.payload->>'launch_year')::int=$12)
      AND ($14::text='' OR p.payload->>'team'=$14)
),
imported_rows AS (
    SELECT r.id,r.title,r.department,src.field,item.value,item.ordinality
    FROM registry r
    JOIN approved_manual_runs a ON a.id=r.id
    JOIN runs x ON x.id=a.run_id
    CROSS JOIN (VALUES ('imported'), ('estimates')) src(field)
    CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(x.precheck->src.field)='array' THEN x.precheck->src.field ELSE '[]'::jsonb END) WITH ORDINALITY item(value,ordinality)
    WHERE ($8::boolean OR r.created_by=$9 OR ($10::boolean AND gpb_can_review($9,r.reviewer_id,r.department)))
      AND $11::int=0 AND $12::int=0 AND $13::int=0 AND $14::text=''
),
annual_coverage AS (
    SELECT (plan->>'effect_year')::int AS effect_year, count(*) AS plans
    FROM year_scope WHERE plan IS NOT NULL GROUP BY 1
), scoped AS (
    SELECT * FROM year_scope
    WHERE $13::int=0 OR EXISTS (SELECT 1 FROM jsonb_array_elements(plan->'quarters') q WHERE (q->>'quarter')::int=$13)
), quarterly AS (
    SELECT (plan->>'effect_year')::int AS effect_year, (plan->>'launch_year')::int AS launch_year,
           (q->>'quarter')::int AS quarter, plan->>'team' AS team, department,
           sum((q->>'income')::numeric) AS income, sum((q->>'payroll')::numeric) AS payroll,
           sum((q->>'infrastructure')::numeric) AS infrastructure,
           sum((q->>'equipment')::numeric) AS equipment, sum((q->>'hiring')::numeric) AS hiring,
           count(*) AS initiatives
    FROM scoped CROSS JOIN LATERAL jsonb_array_elements(plan->'quarters') q
    WHERE $13=0 OR (q->>'quarter')::int=$13
    GROUP BY 1,2,3,4,5
), financial AS (
    SELECT q.*, sum(q.initiatives) OVER (PARTITION BY q.effect_year,q.quarter) = a.plans AS quarter_complete
    FROM quarterly q JOIN annual_coverage a USING(effect_year)
), facets AS (
    SELECT coalesce(validation_status, 'not_validated') AS status, department, stage, count(*) AS initiatives
    FROM scoped GROUP BY 1, 2, 3
), amounts AS (
    SELECT coalesce(validation_status, 'not_validated') AS status, department,
           amount->>'kind' AS kind, amount->>'period' AS period,
           count(*) AS initiatives, sum((amount->>'kopecks')::numeric) AS total_kopecks
    FROM scoped
    WHERE amount->>'kopecks' IS NOT NULL
    GROUP BY 1, 2, 3, 4
), months AS (
    SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM') AS month, count(*) AS initiatives
    FROM scoped GROUP BY 1
)
SELECT jsonb_build_object(
    'financial', coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY effect_year,quarter,department,team,launch_year) FROM financial f),'[]'::jsonb),
    'imported', coalesce((SELECT jsonb_agg(value || jsonb_build_object('id',id,'title',title,'department',department) ORDER BY title,id,value->>'period') FROM imported_rows WHERE field='imported'),'[]'::jsonb),
    'estimates', coalesce((SELECT jsonb_agg(value || jsonb_build_object('id',id,'title',title,'department',department) ORDER BY title,id,ordinality) FROM imported_rows WHERE field='estimates'),'[]'::jsonb),
    'total', (SELECT count(*) FROM scoped),
    'counts', coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY status, department, stage) FROM facets f), '[]'::jsonb),
    'effects', coalesce((SELECT jsonb_agg(to_jsonb(a) ORDER BY status, department, kind, period) FROM amounts a), '[]'::jsonb),
    'without_amount', (SELECT count(*) FROM scoped WHERE amount->>'kopecks' IS NULL),
    'monthly', coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY month) FROM months m), '[]'::jsonb)
)
