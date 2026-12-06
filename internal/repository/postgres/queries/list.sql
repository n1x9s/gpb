, page AS (
    SELECT * FROM registry
    ORDER BY created_at DESC, id
    LIMIT $8 OFFSET $9
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM registry),
    'items', coalesce((
        SELECT jsonb_agg(to_jsonb(page) ORDER BY created_at DESC, id)
        FROM page
    ), '[]'::jsonb)
)
