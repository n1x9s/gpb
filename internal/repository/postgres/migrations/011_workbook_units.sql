-- Legacy runs have no unit flag. Read the original workbook once per version,
-- including cover sheets. Use explicit Cyrillic case folding for C locales.
WITH units AS MATERIALIZED (
    SELECT v.id, EXISTS (
        SELECT 1
        FROM jsonb_array_elements(CASE WHEN jsonb_typeof(v.workbook->'cells')='array'
                                     THEN v.workbook->'cells' ELSE '[]'::jsonb END) cell
        WHERE translate(cell->>'value','АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ','абвгдеёжзийклмнопрстуфхцчшщъыьэюя') COLLATE "C"
              ~ '(условн[а-яё]*[[:space:] ]+(ден[а-яё]*\.?|единиц[а-яё]*)|(^|[^а-яё])у\.[[:space:]]*е\.)'
    ) AS conditional
    FROM file_versions v
    WHERE EXISTS (SELECT 1 FROM runs r WHERE r.version_id=v.id AND jsonb_typeof(r.precheck)='object'
                  AND NOT r.precheck ? 'conditional_units')
)
UPDATE runs r SET precheck=r.precheck||jsonb_build_object('conditional_units',u.conditional)
FROM units u WHERE r.version_id=u.id AND jsonb_typeof(r.precheck)='object'
AND NOT r.precheck ? 'conditional_units';

-- Enrich only the read model, keeping the parser's signed-off rows untouched.
CREATE VIEW workbook_financial_rows AS
SELECT s.id, s.status, s.estimates, (
    SELECT jsonb_agg(row_data || jsonb_build_object('conditional_units',
            coalesce(r.precheck->'conditional_units'='true'::jsonb,false)) ORDER BY n)
    FROM jsonb_array_elements(CASE WHEN jsonb_typeof(s.imported)='array'
                                 THEN s.imported ELSE '[]'::jsonb END) WITH ORDINALITY AS rows(row_data,n)
) AS imported
FROM current_financial_sources s JOIN runs r ON r.id=s.run_id;
