, year_scope AS (
    SELECT r.*, p.payload AS plan, a.imported, a.estimates,
           -- A workbook supplies either native Excel rows or a model amount.
           -- Never fall back to a prior run's model total for an approved source.
           CASE WHEN model.finance->'auto_returned' IS DISTINCT FROM 'true'::jsonb
                     AND p.id IS NULL AND a.imported->0 IS NULL AND a.estimates->0 IS NULL
                     AND model.precheck->'imported'->0 IS NULL AND model.precheck->'estimates'->0 IS NULL
                     AND model.precheck->'conditional_units' IS DISTINCT FROM 'true'::jsonb
                THEN r.amount END AS model_amount
    FROM registry r
    LEFT JOIN workbook_financial_rows a ON a.id=r.id AND a.status IN ('completed','manual_reviewed')
    LEFT JOIN runs model ON model.id=r.validation_task_id
    LEFT JOIN current_financial_plans p ON p.id=r.id
    WHERE ($8::boolean OR r.created_by=$9 OR ($10::boolean AND gpb_can_review($9,r.reviewer_id,r.department)))
      AND ($11::int=0 OR (p.payload->>'effect_year')::int=$11)
      AND ($12::int=0 OR (p.payload->>'launch_year')::int=$12)
      AND ($14::text='' OR p.payload->>'team'=$14)
),
annual_coverage AS (
    SELECT (plan->>'effect_year')::int AS effect_year, count(*) AS plans
    FROM year_scope WHERE plan IS NOT NULL GROUP BY 1
), scoped AS (
    SELECT * FROM year_scope
    WHERE $13::int=0 OR EXISTS (SELECT 1 FROM jsonb_array_elements(plan->'quarters') q WHERE (q->>'quarter')::int=$13)
), imported_rows AS (
    SELECT s.id,s.title,s.department,src.field,item.value,item.ordinality
    FROM scoped s
    CROSS JOIN LATERAL (VALUES ('imported',s.imported), ('estimates',s.estimates)) src(field,entries)
    CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(src.entries)='array' THEN src.entries ELSE '[]'::jsonb END) WITH ORDINALITY item(value,ordinality)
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
           model_amount->>'kind' AS kind, model_amount->>'period' AS period,
           count(*) AS initiatives, sum((model_amount->>'kopecks')::numeric) AS total_kopecks
    FROM scoped
    WHERE model_amount->>'kopecks' IS NOT NULL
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
    'without_amount', (SELECT count(*) FROM scoped WHERE model_amount->>'kopecks' IS NULL
        AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(scoped.imported) item
                        WHERE item->>'conditional_units' = 'false')),
    'monthly', coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY month) FROM months m), '[]'::jsonb)
)
