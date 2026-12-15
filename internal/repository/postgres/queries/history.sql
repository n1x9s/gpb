WITH initiative AS (
    SELECT id, created_by, reviewer_id, department FROM initiatives WHERE id = $1 AND ($6 OR created_by = $2 OR ($3 AND gpb_can_review($2,reviewer_id,department)))
), page AS (
    SELECT v.*
    FROM file_versions v
    JOIN initiative i ON i.id = v.initiative_id
    WHERE v.version_no IS NOT NULL OR i.created_by = $2 OR ($3 AND gpb_can_review($2,i.reviewer_id,i.department))
    ORDER BY v.created_at DESC, v.id
    LIMIT $4 OFFSET $5
), entries AS (
    SELECT v.id, v.created_at, jsonb_build_object(
        'version_id', v.id, 'version_no', v.version_no, 'filename', v.filename,
        'sha256', v.sha256, 'publication_status', v.publication_status, 'uploaded_at', v.created_at,
        'tasks', coalesce((
            SELECT jsonb_agg(jsonb_build_object(
                'task_id', r.id, 'status', r.status, 'step', r.step, 'attempt', r.attempt,
                'snapshot_current', (
                    r.id = i.current_task_id AND r.version_id = i.current_version_id AND
                    coalesce(r.card->>'title','') = i.title AND
                    coalesce(r.card->>'description','') = i.description AND
                    coalesce(r.card->>'department','') = i.department AND
                    coalesce(r.card->>'stage','') = i.stage AND
                    coalesce(r.card->>'process','') = i.process AND
                    coalesce(r.card->>'expected_outcome','') = i.expected_outcome
                ),
                'novelty', r.novelty, 'finance', r.finance, 'block_reason', r.block_reason,
                'error_code', r.error_code, 'created_at', r.created_at
            ) ORDER BY r.created_at DESC, r.id)
            FROM runs r JOIN initiatives i ON i.id = r.initiative_id WHERE r.version_id = v.id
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
