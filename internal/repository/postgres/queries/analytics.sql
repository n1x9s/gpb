, facets AS (
    SELECT coalesce(validation_status, 'not_validated') AS status, department, stage, count(*) AS initiatives
    FROM registry GROUP BY 1, 2, 3
), amounts AS (
    SELECT coalesce(validation_status, 'not_validated') AS status, department,
           amount->>'kind' AS kind, amount->>'period' AS period,
           count(*) AS initiatives, sum((amount->>'kopecks')::numeric) AS total_kopecks
    FROM registry
    WHERE amount->>'kopecks' IS NOT NULL
    GROUP BY 1, 2, 3, 4
), months AS (
    SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM') AS month, count(*) AS initiatives
    FROM registry GROUP BY 1
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM registry),
    'counts', coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY status, department, stage) FROM facets f), '[]'::jsonb),
    'effects', coalesce((SELECT jsonb_agg(to_jsonb(a) ORDER BY status, department, kind, period) FROM amounts a), '[]'::jsonb),
    'without_amount', (SELECT count(*) FROM registry WHERE amount->>'kopecks' IS NULL),
    'monthly', coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY month) FROM months m), '[]'::jsonb)
)
