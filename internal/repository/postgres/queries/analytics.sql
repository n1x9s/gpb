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
      AND ($11::int=0 OR coalesce(a.confirmed_year,(p.payload->>'effect_year')::int)=$11 OR EXISTS (
          SELECT 1 FROM jsonb_array_elements(a.imported) x WHERE x->>'period'=$11::int::text))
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
), annual_sources AS (
    SELECT s.id,s.title,s.department,s.process,s.plan,s.imported, CASE WHEN y.effect_kind='actual' AND (y.measurement IS NULL OR y.net_kopecks IS NULL OR (y.measurement->>'kopecks')::numeric IS DISTINCT FROM y.net_kopecks) THEN NULL ELSE y.effect_kind END AS confirmed_kind,
           dense_rank() OVER (ORDER BY fv.sha256) AS file_group,
           CASE WHEN cur.finance->'amount'->>'period'='annual'
                THEN cur.finance->'amount' END AS amount
    FROM scoped s
    JOIN file_versions fv ON fv.id=s.current_version_id
    LEFT JOIN pending_effect_year y ON y.id=s.id
    JOIN runs cur ON cur.id=s.current_task_id AND cur.version_id=fv.id
    WHERE s.plan IS NOT NULL OR s.imported->0 IS NOT NULL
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
    -- Compare the automated and human outcomes only for the same current snapshot.
    SELECT coalesce(cur.finance->>'status', 'not_validated') AS status,
           s.department, s.stage, coalesce(latest.decision, 'none') AS decision, count(*) AS initiatives
    FROM scoped s
    LEFT JOIN runs cur ON cur.id=s.current_task_id AND cur.version_id=s.current_version_id
      AND cur.initiative_id=s.id
      AND coalesce(cur.card->>'title','')=s.title AND coalesce(cur.card->>'description','')=s.description
      AND coalesce(cur.card->>'department','')=s.department AND coalesce(cur.card->>'stage','')=s.stage
      AND coalesce(cur.card->>'process','')=s.process AND coalesce(cur.card->>'expected_outcome','')=s.expected_outcome
    LEFT JOIN LATERAL (
        SELECT decision FROM reviews WHERE run_id=cur.id AND version_id=cur.version_id AND initiative_id=s.id
        ORDER BY revision DESC LIMIT 1
    ) latest ON true
    GROUP BY 1,2,3,4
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
    'annual', coalesce((SELECT jsonb_agg(jsonb_build_object(
        'id',id,'title',title,'department',department,'process',process,'file_group',file_group,
        'confirmed_kind',confirmed_kind,'kind',CASE WHEN amount->>'kind'='forecast' THEN 'forecast' END,'net',amount->>'kopecks',
        'team',plan->>'team','year',plan->'effect_year','quarters',plan->'quarters'
    ) ORDER BY title,id) FROM annual_sources),'[]'::jsonb),
    'financial', coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY effect_year,quarter,department,team,launch_year) FROM financial f),'[]'::jsonb),
    'imported', coalesce((SELECT jsonb_agg(value || jsonb_build_object('id',id,'title',title,'department',department) ORDER BY title,id,value->>'period') FROM imported_rows WHERE field='imported'),'[]'::jsonb),
    'estimates', coalesce((SELECT jsonb_agg(value || jsonb_build_object('id',id,'title',title,'department',department) ORDER BY title,id,ordinality) FROM imported_rows WHERE field='estimates'),'[]'::jsonb),
    'total', (SELECT count(*) FROM scoped),
    'counts', coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY status, department, stage, decision) FROM facets f), '[]'::jsonb),
    'effects', coalesce((SELECT jsonb_agg(to_jsonb(a) ORDER BY status, department, kind, period) FROM amounts a), '[]'::jsonb),
    'without_amount', (SELECT count(*) FROM scoped WHERE model_amount->>'kopecks' IS NULL
        AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(scoped.imported) item
                        WHERE item->>'conditional_units' = 'false')),
    'monthly', coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY month) FROM months m), '[]'::jsonb)
)
