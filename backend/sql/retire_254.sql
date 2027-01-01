-- Retire the old libraries and board game. User-authored course content,
-- project notes, music and the other Games share storage and must survive.
CREATE TABLE IF NOT EXISTS lifeos_migration_marks (name text PRIMARY KEY);
DO $cleanup$
DECLARE retired text[]:=ARRAY['books','newsroom','notes','chess','audiobooks'];
BEGIN
 INSERT INTO lifeos_migration_marks(name) VALUES('retired-254') ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN RETURN; END IF;
 DELETE FROM lifeos_record_history WHERE app=ANY(retired) OR (app='hobbies' AND kind IN ('study','chess-desk'));
 DELETE FROM lifeos_listen WHERE app=ANY(retired);
 DELETE FROM lifeos_saved_reference WHERE app=ANY(retired) OR (app='hobbies' AND item IN (SELECT id FROM lifeos_item WHERE app='hobbies' AND kind='study'));
 DELETE FROM lifeos_handoff WHERE app=ANY(retired);
 DELETE FROM lifeos_delivery WHERE app=ANY(retired) OR (app='hobbies' AND event LIKE 'chess-%');
 DELETE FROM lifeos_notice WHERE app=ANY(retired) OR (app='hobbies' AND event LIKE 'chess-%');
 DELETE FROM lifeos_usage_point WHERE app=ANY(retired);
 DELETE FROM lifeos_storage_limit WHERE app=ANY(retired);
 DELETE FROM lifeos_app_policy WHERE app=ANY(retired);
 DELETE FROM lifeos_app_lock WHERE app=ANY(retired);
 -- File parts, leases, file tickets and listen positions have cascading FKs.
 DELETE FROM lifeos_item WHERE app=ANY(retired) OR (app='hobbies' AND kind IN ('study','chess-desk','package-record'));
 UPDATE lifeos_dashboard SET widgets=widgets-'invitations' WHERE widgets ? 'invitations';
 UPDATE lifeos_preferences SET body=body||jsonb_strip_nulls(jsonb_build_object(
   'appOrder',(NULLIF(body->'appOrder','null'::jsonb))-retired,
   'favorites',(NULLIF(body->'favorites','null'::jsonb))-retired,
   'appThemes',(NULLIF(body->'appThemes','null'::jsonb))-retired,
   'appAccents',(NULLIF(body->'appAccents','null'::jsonb))-retired,
   'defaultApp',CASE WHEN body->>'defaultApp'=ANY(retired) THEN 'home' END
 )) WHERE jsonb_typeof(body)='object' AND body::text ~ '"(books|chess|audiobooks|newsroom|notes)"';
 -- Empty installations require no additional work on encrypted records.
INSERT INTO lifeos_migration_marks(name)
 SELECT 'log-254' WHERE NOT EXISTS (
   SELECT FROM lifeos_item WHERE app='hobbies' AND kind IN ('practice','career')
 ) ON CONFLICT DO NOTHING;
DELETE FROM lifeos_migration_marks WHERE name='chess-240';
 ALTER TABLE lifeos_app_lock DROP COLUMN IF EXISTS inherited_games;
 DROP TABLE IF EXISTS book_passages,hobby_matches,hobby_sync,hobby_archive,hobby_pack,hobby_catalog;
END $cleanup$;
