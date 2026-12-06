WITH initiative AS (
    SELECT id, created_by FROM initiatives WHERE id = $1
), page AS (
    SELECT v.*
    FROM file_versions v
    JOIN initiative i ON i.id = v.initiative_id
    WHERE v.version_no IS NOT NULL OR i.created_by = $2 OR $3
    ORDER BY v.created_at DESC, v.id
    LIMIT $4 OFFSET $5
), entries AS (
    SELECT v.id, v.created_at, jsonb_build_object(
        'version_id', v.id, 'version_no', v.version_no, 'filename', v.filename,
        'sha256', v.sha256, 'publication_status', v.publication_status, 'uploaded_at', v.created_at,
        'tasks', coalesce((
            SELECT jsonb_agg(jsonb_build_object(
                'task_id', id, 'status', status, 'step', step,
                'novelty', novelty, 'finance', finance, 'block_reason', block_reason,
                'error_code', error_code, 'created_at', created_at
            ) ORDER BY created_at DESC, id)
            FROM runs WHERE version_id = v.id
        ), '[]'::jsonb),
        'reviews', coalesce((
            SELECT jsonb_agg(to_jsonb(review) ORDER BY revision)
            FROM reviews review WHERE version_id = v.id
        ), '[]'::jsonb)
    ) AS entry
    FROM page v
)
SELECT coalesce((
    SELECT jsonb_agg(entry ORDER BY created_at DESC, id) FROM entries
), '[]'::jsonb)
FROM initiative
