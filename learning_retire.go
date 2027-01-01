package main

import _ "embed"

//go:embed academy_author.md
var academyAuthorGuide string

// Only the dedicated cached articles are retired. Study links retain their
// public oldid attribution. Foreign keys cascade item-specific metadata.
const retireAcademyArticles = `
DO $cleanup$
DECLARE n bigint; b bigint; left_count bigint; left_bytes bigint;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='lifeos_item'::regclass AND conname='no_retired_academy_articles') THEN
    ALTER TABLE lifeos_item ADD CONSTRAINT no_retired_academy_articles CHECK(app <> 'learning' OR kind <> 'wiki') NOT VALID;
  END IF;
  WITH removed AS (
    DELETE FROM lifeos_item WHERE app='learning' AND kind='wiki' RETURNING octet_length(payload) AS bytes
  ) SELECT count(*),coalesce(sum(bytes),0) INTO n,b FROM removed;
  SELECT count(*),coalesce(sum(octet_length(payload)),0) INTO left_count,left_bytes
    FROM lifeos_item WHERE app='learning' AND kind='wiki';
  IF left_count <> 0 THEN RAISE EXCEPTION 'Retired Academy articles still present'; END IF;
  RAISE NOTICE 'Academy article cleanup: % rows / % payload bytes before, % rows / % payload bytes after. Database space reusable, no OS reclaim assumed.', n,b,left_count,left_bytes;
END $cleanup$;`
