SELECT to_jsonb(c) || jsonb_build_object(
    'novelty', task.novelty,
    'finance', task.finance,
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
WHERE c.id = $1
