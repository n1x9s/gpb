, visible AS (
    SELECT * FROM registry WHERE ($10 = '' OR ($10 = 'author' AND created_by = $11) OR ($10 = 'reviewer' AND reviewer_id = $11))
), page AS (
    SELECT * FROM visible
    ORDER BY created_at DESC, id
    LIMIT $8 OFFSET $9
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM visible),
    'items', coalesce((
        SELECT jsonb_agg(to_jsonb(page) ORDER BY created_at DESC, id)
        FROM page
    ), '[]'::jsonb)
)
