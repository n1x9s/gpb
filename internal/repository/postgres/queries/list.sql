, visible AS (
    SELECT * FROM registry WHERE ($13 = '' OR ($13 = 'author' AND created_by = $9) OR ($13 = 'reviewer' AND reviewer_id = $9))
), page AS (
    SELECT * FROM visible
    ORDER BY created_at DESC, id
    LIMIT $11 OFFSET $12
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM visible),
    'items', coalesce((
        SELECT jsonb_agg(to_jsonb(page) ORDER BY created_at DESC, id)
        FROM page
    ), '[]'::jsonb)
)
