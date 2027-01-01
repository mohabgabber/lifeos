-- Scratch databases only. No persistent functions, rows or content leave the
-- database. Hash each row before sorting so large binary parts stay out of the
-- aggregate and a restore can safely reorder the underlying heap.
CREATE OR REPLACE FUNCTION pg_temp.lifeos_restore_fingerprint() RETURNS text
LANGUAGE plpgsql AS $audit$
DECLARE
  t text;
  fingerprint text;
  summary text := '';
BEGIN
  FOR t IN
    SELECT tablename FROM pg_catalog.pg_tables
    WHERE schemaname=current_schema() AND (
      tablename IN ('members','entries','uploads','upload_versions','sessions','household',
        'installation','stock_prices')
      OR tablename ~ '^(lifeos|finance|music|cinema|media|research|hobby)_'
    )
    ORDER BY tablename COLLATE "C"
  LOOP
    EXECUTE format($query$
      SELECT encode(sha256(convert_to(string_agg(h, '' ORDER BY h COLLATE "C"),'UTF8')),'hex')
      FROM (SELECT encode(sha256(convert_to(to_jsonb(x)::text,'UTF8')),'hex') AS h
            FROM %I.%I x) digests
    $query$,current_schema(),t) INTO fingerprint;
    -- An additive migration can create new, empty tables.
    IF fingerprint IS NOT NULL THEN
      summary := summary || t || ':' || fingerprint || E'\n';
    END IF;
  END LOOP;
  IF summary='' OR NOT EXISTS (SELECT FROM members WHERE active AND role='owner') THEN
    RAISE EXCEPTION 'Missing household restore reference';
  END IF;
  RETURN encode(sha256(convert_to(summary,'UTF8')),'hex');
END
$audit$ SET timezone='UTC' SET bytea_output='hex' SET datestyle='ISO, YMD';

SELECT pg_temp.lifeos_restore_fingerprint();
