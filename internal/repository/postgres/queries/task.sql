SELECT jsonb_build_object(
    'task_id', t.id, 'result_id', CASE WHEN t.status = 'completed' THEN t.id END,
    'initiative_id', t.initiative_id, 'version_id', t.version_id,
    'processing_status', t.status, 'step', t.step, 'attempt', t.attempt,
    'novelty', t.novelty, 'finance', t.finance, 'block_reason', t.block_reason,
    'error_code', t.error_code, 'error_message', t.error_message,
    'created_at', t.created_at, 'finished_at', t.finished_at,
    'checkpoints', coalesce((
        SELECT jsonb_agg(jsonb_build_object('step', step, 'finished_at', finished_at) ORDER BY finished_at, step)
        FROM checkpoints WHERE run_id = t.id
    ), '[]'::jsonb),
    'snapshot_current', (
        t.id = i.current_task_id AND t.version_id = i.current_version_id AND
        coalesce(t.card->>'title','') = i.title AND
        coalesce(t.card->>'description','') = i.description AND
        coalesce(t.card->>'department','') = i.department AND
        coalesce(t.card->>'stage','') = i.stage AND
        coalesce(t.card->>'process','') = i.process AND
        coalesce(t.card->>'expected_outcome','') = i.expected_outcome
    )
), i.created_by, v.version_no IS NULL, t.status, i.reviewer_id
FROM runs t
JOIN initiatives i ON i.id = t.initiative_id
JOIN file_versions v ON v.id = t.version_id
WHERE t.id = $1
