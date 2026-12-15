, visible AS (
    SELECT * FROM registry WHERE ($13 = '' OR ($13 = 'author' AND created_by = $9) OR ($13 = 'reviewer' AND $10 AND gpb_can_review($9,reviewer_id,department)) OR ($13 = 'observer' AND gpb_is_observer(id,$9)))
), page AS (
    SELECT * FROM visible
    ORDER BY created_at DESC, id
    LIMIT $11 OFFSET $12
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM visible),
    'items', coalesce((
        SELECT jsonb_agg(CASE WHEN NOT ($8 OR created_by=$9 OR ($10 AND gpb_can_review($9,reviewer_id,department)))
         THEN to_jsonb(page) || jsonb_build_object('amount',NULL,'current_finance_status',NULL,'validation_status',NULL,'validation_task_id',NULL,'validation_source',NULL)
         ELSE to_jsonb(page) END ORDER BY created_at DESC, id)
        FROM page
    ), '[]'::jsonb)
)
