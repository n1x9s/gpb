, visible AS (
    SELECT * FROM registry WHERE ($13 = '' OR ($13 = 'author' AND created_by = $9) OR ($13 = 'reviewer' AND $10 AND gpb_can_review($9,reviewer_id,department)) OR ($13 = 'observer' AND gpb_is_observer(id,$9)))
), classified AS (
    SELECT v.*, CASE WHEN allowed THEN fv.version_no END AS version_no,
      (allowed AND current_snapshot AND returned) AS auto_returned,
      CASE
        WHEN v.processing_status IS NULL THEN 'draft'
        WHEN NOT allowed THEN 'review'
        WHEN NOT current_snapshot THEN 'draft'
        WHEN returned THEN 'clarification'
        WHEN decision='approved' THEN 'confirmed'
        WHEN decision='changes_requested' OR v.processing_status='waiting_clarification' THEN 'clarification'
        ELSE 'review'
      END AS board_status
    FROM visible v
    LEFT JOIN file_versions fv ON fv.id=v.current_version_id
    LEFT JOIN runs r ON r.id=v.current_task_id
    LEFT JOIN LATERAL (
        SELECT decision FROM reviews WHERE run_id=v.current_task_id AND version_id=v.current_version_id
        ORDER BY revision DESC LIMIT 1
    ) latest ON true
    CROSS JOIN LATERAL (
        SELECT ($8 OR v.created_by=$9 OR ($10 AND gpb_can_review($9,v.reviewer_id,v.department))) AS allowed,
            (r.status='completed' AND r.finance->'auto_returned' IS NOT DISTINCT FROM 'true'::jsonb) AS returned,
            (r.version_id=v.current_version_id AND
             coalesce(r.card->>'title','')=v.title AND coalesce(r.card->>'description','')=v.description AND
             coalesce(r.card->>'department','')=v.department AND coalesce(r.card->>'stage','')=v.stage AND
             coalesce(r.card->>'process','')=v.process AND coalesce(r.card->>'expected_outcome','')=v.expected_outcome) AS current_snapshot
    ) access_flags
    WHERE $15::int=0 OR (allowed AND EXISTS (
        SELECT 1 FROM current_financial_plans p, jsonb_array_elements(p.payload->'quarters') q
        WHERE p.id=v.id AND (q->>'quarter')::int=$15
    ))
), filtered AS (
    SELECT * FROM classified WHERE $14='' OR board_status=$14
), page AS (
    SELECT * FROM filtered
    ORDER BY created_at DESC, id
    LIMIT $11 OFFSET $12
)
SELECT jsonb_build_object(
    'total', (SELECT count(*) FROM filtered),
    'items', coalesce((
        SELECT jsonb_agg(CASE WHEN NOT ($8 OR created_by=$9 OR ($10 AND gpb_can_review($9,reviewer_id,department)))
         THEN to_jsonb(page) || jsonb_build_object('amount',NULL,'current_finance_status',NULL,'validation_status',NULL,'validation_task_id',NULL,'validation_source',NULL)
         ELSE to_jsonb(page) END ORDER BY created_at DESC, id)
        FROM page
    ), '[]'::jsonb)
)
