CREATE UNLOGGED TABLE IF NOT EXISTS lifeos_playback_relay (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL CHECK (app IN ('music','cinema')),
 payload bytea NOT NULL, expires timestamptz NOT NULL, PRIMARY KEY (member,app)
);
CREATE INDEX IF NOT EXISTS lifeos_playback_expiry ON lifeos_playback_relay(expires);
CREATE TABLE IF NOT EXISTS music_player (
 member text PRIMARY KEY REFERENCES members(id),
 session_key text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 device text NOT NULL,
 current_id text NOT NULL,
 position float8 NOT NULL DEFAULT 0,
 touched timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE music_player ADD COLUMN IF NOT EXISTS pending_handoff boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS music_devices (
 session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
 member text NOT NULL REFERENCES members(id), device text NOT NULL, label text NOT NULL,
 seen timestamptz NOT NULL DEFAULT now(),
 UNIQUE(member,device)
);
ALTER TABLE music_devices ADD COLUMN IF NOT EXISTS relay boolean NOT NULL DEFAULT false;
ALTER TABLE music_devices ADD COLUMN IF NOT EXISTS command text NOT NULL DEFAULT '';
ALTER TABLE music_devices ADD COLUMN IF NOT EXISTS command_id text NOT NULL DEFAULT '';
ALTER TABLE music_devices ADD COLUMN IF NOT EXISTS command_at timestamptz;
CREATE TABLE IF NOT EXISTS music_move (
 member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
 sender text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 receiver text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 item text NOT NULL, nonce text NOT NULL, payload bytea NOT NULL,
 opened boolean NOT NULL DEFAULT false, expires timestamptz NOT NULL DEFAULT (now()+interval '40 seconds')
);
CREATE TABLE IF NOT EXISTS music_listens (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 member text NOT NULL REFERENCES members(id), item text NOT NULL,
 seconds float8 NOT NULL, at_time timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS music_recaps ON music_listens(member,at_time);
CREATE TABLE IF NOT EXISTS radio_job(
 id text PRIMARY KEY,owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,station text NOT NULL,kind text NOT NULL,state text NOT NULL DEFAULT 'scheduled',due timestamptz NOT NULL,minutes integer NOT NULL,bytes bigint NOT NULL DEFAULT 0,result text NOT NULL DEFAULT '', touched timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS radio_pending ON radio_job(due) WHERE state='scheduled';
CREATE TABLE IF NOT EXISTS radio_part(job text NOT NULL REFERENCES radio_job(id) ON DELETE CASCADE,part integer NOT NULL,sealed bytea NOT NULL,PRIMARY KEY(job,part));
CREATE TABLE IF NOT EXISTS music_conversions(
 id text PRIMARY KEY, item text NOT NULL, profile text NOT NULL,
 status text NOT NULL CHECK(status IN ('queued','working','failed','ready')),
 session_key text NOT NULL, ticket text NOT NULL, touched timestamptz NOT NULL DEFAULT now(),
 UNIQUE(item,profile)
);
CREATE OR REPLACE FUNCTION music_cleanup() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.app='music' AND OLD.kind IN ('track','episode','station') THEN
  DELETE FROM music_conversions WHERE item=OLD.id;
  DELETE FROM music_listens WHERE item=OLD.id;
  DELETE FROM music_player WHERE current_id=OLD.id;
  DELETE FROM lifeos_item WHERE app='music' AND parent=OLD.id AND kind='progress';
  DELETE FROM lifeos_item WHERE app='music' AND parent=OLD.id AND kind='origin';
 END IF;
 RETURN OLD;
END $$;
CREATE OR REPLACE TRIGGER music_on_delete AFTER DELETE ON lifeos_item FOR EACH ROW EXECUTE FUNCTION music_cleanup();

CREATE TABLE IF NOT EXISTS music_envelope (app text NOT NULL DEFAULT 'music' CHECK(app='music'),file_id text PRIMARY KEY,data bytea NOT NULL,FOREIGN KEY(app,file_id) REFERENCES lifeos_file(app,id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS music_sonic (app text NOT NULL DEFAULT 'music' CHECK(app='music'),file_id text PRIMARY KEY,bpm float8 NOT NULL,energy float8 NOT NULL,pitch int NOT NULL,FOREIGN KEY(app,file_id) REFERENCES lifeos_file(app,id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS music_auto_episode(
 app text NOT NULL DEFAULT 'music' CHECK(app='music'),
 feed text NOT NULL, episode text PRIMARY KEY,
 retry int NOT NULL DEFAULT 0, available timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(app,feed) REFERENCES lifeos_item(app,id) ON DELETE CASCADE,
 FOREIGN KEY(app,episode) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS music_auto_pending ON music_auto_episode(available);

CREATE TABLE IF NOT EXISTS lifeos_show_cover (
 app text NOT NULL DEFAULT 'music' CHECK(app='music'),
 owner text NOT NULL, item text PRIMARY KEY, cover bytea NOT NULL,
 FOREIGN KEY(app,owner,item) REFERENCES lifeos_item(app,owner,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS lifeos_feed_counts ON lifeos_item(parent,owner,audience)
 WHERE app='music' AND kind='episode';
