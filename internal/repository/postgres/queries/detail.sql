SELECT to_jsonb(c) || jsonb_build_object(
    'can_review', c.created_by<>$2 AND $3 AND gpb_can_review($2,c.reviewer_id,c.department),
    'observer_only', NOT ($4 OR c.created_by=$2 OR ($3 AND gpb_can_review($2,c.reviewer_id,c.department))) AND gpb_is_observer(c.id,$2),
    -- Only totals from the current workbook. Never expose source cells or measurement evidence.
    'observer_summary', CASE WHEN current_snapshot AND gpb_is_observer(c.id,$2)
        AND task.status IN ('completed','manual_reviewed','waiting_manual_review')
        AND task.precheck->>'status'='ready_for_ai'
        AND task.finance->'auto_returned' IS DISTINCT FROM 'true'::jsonb
        AND jsonb_typeof(task.precheck->'imported')='array' AND task.precheck->'imported'->0 IS NOT NULL
    THEN (SELECT jsonb_agg(jsonb_build_object(
        'period',coalesce(y.effect_year::text,nullif(item->>'period',''),'Период не указан'),
        'kind',CASE WHEN y.effect_kind='forecast' OR (y.effect_kind='actual' AND y.net_kopecks=(y.measurement->>'kopecks')::numeric) THEN y.effect_kind
            WHEN y.effect_kind IS NULL AND task.precheck->'imported'->1 IS NULL
              AND task.finance#>>'{amount,kind}'='forecast' AND task.finance#>>'{amount,period}'='annual'
              AND y.net_kopecks::text=task.finance#>>'{amount,kopecks}' THEN 'forecast' END,
        'conditional',coalesce(task.precheck->>'conditional_units'='true',false),
        'income',item->>'income','expense',item->>'expense','savings',coalesce(item->>'savings','0'),
        'net',((item->>'income')::numeric + coalesce((item->>'savings')::numeric,0) - (item->>'expense')::numeric)::text
        ) ORDER BY n)
        FROM jsonb_array_elements(task.precheck->'imported') WITH ORDINALITY AS rows(item,n)
        LEFT JOIN pending_effect_year y ON y.run_id=task.id
        WHERE item->>'income' IS NOT NULL AND item->>'expense' IS NOT NULL)
    WHEN current_snapshot AND gpb_is_observer(c.id,$2) AND task.status='completed'
        AND task.finance->>'status'='verified' AND task.finance#>>'{amount,kopecks}' IS NOT NULL
        AND task.finance->'auto_returned' IS DISTINCT FROM 'true'::jsonb
        AND task.precheck->>'conditional_units' IS DISTINCT FROM 'true'
        AND task.precheck->'estimates'->0 IS NULL AND task.precheck->'imported'->0 IS NULL
    THEN jsonb_build_array(jsonb_build_object('total',task.finance#>>'{amount,kopecks}',
        'period',CASE task.finance#>>'{amount,period}' WHEN 'annual' THEN 'За год' WHEN 'monthly' THEN 'За месяц' ELSE 'Период не указан' END,
        'kind',CASE WHEN task.finance#>>'{amount,kind}'='forecast' THEN 'forecast' END))
    END,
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
