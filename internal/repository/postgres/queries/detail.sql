SELECT to_jsonb(c) || jsonb_build_object(
    'can_review', c.created_by<>$2 AND $3 AND gpb_can_review($2,c.reviewer_id,c.department),
    'observer_only', NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) AND gpb_is_observer(c.id,$2),
    'amount', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE c.amount END,
    'current_finance_status', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE c.current_finance_status END,
    'validation_status', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE c.validation_status END,
    'validation_task_id', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE c.validation_task_id END,
    'validation_source', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE c.validation_source END,
    'novelty', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE task.novelty END,
    'finance', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN NULL ELSE task.finance END,
    'snapshot_current', current_snapshot,
    'auto_returned', coalesce(current_snapshot AND task.status='completed'
        AND ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department)))
        AND task.finance->'auto_returned'='true'::jsonb, false),
    'versions', CASE WHEN NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) THEN '[]'::jsonb ELSE coalesce((
        SELECT jsonb_agg(
            jsonb_build_object(
                'id', id, 'version_no', version_no,
                'created_at', created_at, 'publication_status', publication_status
            ) ORDER BY created_at DESC, id
        )
        FROM file_versions
        WHERE initiative_id = c.id
          AND (version_no IS NOT NULL OR c.created_by = $2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department)))
    ), '[]'::jsonb) END
)
FROM registry_cards c
LEFT JOIN runs task ON task.id = c.current_task_id
CROSS JOIN LATERAL (SELECT CASE WHEN task.id IS NULL THEN NULL ELSE (
        task.id = c.current_task_id AND task.version_id = c.current_version_id AND
        coalesce(task.card->>'title','') = c.title AND
        coalesce(task.card->>'description','') = c.description AND
        coalesce(task.card->>'department','') = c.department AND
        coalesce(task.card->>'stage','') = c.stage AND
        coalesce(task.card->>'process','') = c.process AND
        coalesce(task.card->>'expected_outcome','') = c.expected_outcome
    ) END AS current_snapshot) snapshot
WHERE c.id = $1 AND ($4 OR c.created_by = $2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department)) OR gpb_is_observer(c.id,$2))
