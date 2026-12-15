WITH registry AS (
    SELECT * FROM registry_cards
    WHERE ($1 = '' OR strpos(lower(id::text || ' ' || coalesce(external_id,'') || ' ' || title || ' ' || description || ' ' || process || ' ' || expected_outcome), lower($1)) > 0)
      AND ($2 = '' OR department = $2)
      AND ($3 = '' OR stage = $3)
      AND ($4 = '' OR (($8::boolean OR created_by=$9 OR ($10::boolean AND gpb_can_review($9,reviewer_id,department))) AND coalesce(validation_status, 'not_validated') = $4))
      AND ($5 = '' OR coalesce(novelty_status, 'not_checked') = $5)
      AND ($6::timestamptz IS NULL OR created_at >= $6)
      AND ($7::timestamptz IS NULL OR created_at < $7)
      AND ($8::boolean OR created_by = $9 OR ($10::boolean AND gpb_can_review($9,reviewer_id,department)) OR gpb_is_observer(id,$9))
)
