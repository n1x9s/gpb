SELECT to_jsonb(c) || jsonb_build_object(
    'novelty', task.novelty,
    'finance', task.finance,
    'snapshot_current', CASE WHEN task.id IS NULL THEN NULL ELSE (
        task.id = c.current_task_id AND task.version_id = c.current_version_id AND
        coalesce(task.card->>'title','') = c.title AND
        coalesce(task.card->>'description','') = c.description AND
        coalesce(task.card->>'department','') = c.department AND
        coalesce(task.card->>'stage','') = c.stage AND
        coalesce(task.card->>'process','') = c.process AND
        coalesce(task.card->>'expected_outcome','') = c.expected_outcome
    ) END,
    'versions', coalesce((
        SELECT jsonb_agg(
            jsonb_build_object(
                'id', id, 'version_no', version_no,
                'created_at', created_at, 'publication_status', publication_status
            ) ORDER BY created_at DESC, id
        )
        FROM file_versions
        WHERE initiative_id = c.id
          AND (version_no IS NOT NULL OR c.created_by = $2 OR $3)
    ), '[]'::jsonb)
)
FROM registry_cards c
LEFT JOIN runs task ON task.id = c.current_task_id
WHERE c.id = $1 AND ($4 OR c.created_by = $2 OR ($3 AND c.reviewer_id = $2))
