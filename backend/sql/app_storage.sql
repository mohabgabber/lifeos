CREATE TABLE IF NOT EXISTS media_imports (
 id text PRIMARY KEY, owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL CHECK(app IN ('cinema','music')), state text NOT NULL, payload bytea NOT NULL,
 lease text NOT NULL DEFAULT '', available timestamptz NOT NULL DEFAULT now(),
 created timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE media_imports ADD COLUMN IF NOT EXISTS concealed boolean NOT NULL DEFAULT false;
-- Old encrypted entries remain eligible in the original worker.
ALTER TABLE media_imports ADD COLUMN IF NOT EXISTS direct boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS media_imports_pending ON media_imports(available) WHERE state IN ('running','queued');
CREATE INDEX IF NOT EXISTS media_imports_owner ON media_imports(owner,app,created);
CREATE TABLE IF NOT EXISTS media_sources (
 owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE, app text NOT NULL,
 source text NOT NULL, item text NOT NULL, PRIMARY KEY(owner,app,source)
);

-- Shared infrastructure, each API supplies its own namespace and access rules.
CREATE TABLE IF NOT EXISTS lifeos_app_policy (
 app text NOT NULL, member text NOT NULL REFERENCES members(id),
 enabled boolean NOT NULL DEFAULT true, quota_mb int NOT NULL DEFAULT 2048 CHECK (quota_mb BETWEEN 1 AND 1048576),
 revision int NOT NULL DEFAULT 1,
 PRIMARY KEY (app,member)
);
CREATE TABLE IF NOT EXISTS lifeos_item (
 app text NOT NULL, owner text NOT NULL REFERENCES members(id), id text NOT NULL,
 kind text NOT NULL, audience text NOT NULL DEFAULT 'private' CHECK (audience IN ('private','household','collaborative')),
 parent text NOT NULL DEFAULT '', revision int NOT NULL DEFAULT 1, payload bytea NOT NULL,
 created timestamptz NOT NULL DEFAULT now(), changed timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (app,id), UNIQUE (app,owner,id)
);
CREATE INDEX IF NOT EXISTS lifeos_item_list ON lifeos_item(app,owner,kind,changed);
CREATE INDEX IF NOT EXISTS lifeos_item_parent ON lifeos_item(app,parent);
CREATE INDEX IF NOT EXISTS lifeos_item_shared ON lifeos_item(app,kind,changed) WHERE audience<>'private';
-- Mutation receipts contain opaque proofs only. A repeated offline request
-- must not resurrect deleted rows or create a second copy of a log entry.
CREATE TABLE IF NOT EXISTS lifeos_daily_mutation (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 proof text NOT NULL, stamp timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(member,proof)
);
-- One replaceable, read-only widget grant per session. The encrypted
-- selection is bound to the member and the digest of this grant.
CREATE TABLE IF NOT EXISTS lifeos_daily_widget (
 session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
 proof text NOT NULL UNIQUE, selection bytea NOT NULL, last_read timestamptz
);
-- The background uploader can only submit the explicitly approved sources.
CREATE TABLE IF NOT EXISTS lifeos_daily_device (
    session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
    proof text NOT NULL UNIQUE, selection bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS lifeos_podcast_due (
 app text NOT NULL DEFAULT 'music' CHECK(app='music'), item text PRIMARY KEY, due timestamptz NOT NULL,
 FOREIGN KEY(app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS podcast_due_time ON lifeos_podcast_due(due);
-- Private courses stay encrypted. The wake-up index contains no lesson names.
CREATE TABLE IF NOT EXISTS lifeos_study_due (
 app text NOT NULL DEFAULT 'learning' CHECK(app='learning'), item text NOT NULL, due timestamptz NOT NULL,
 sent boolean NOT NULL DEFAULT false, PRIMARY KEY(item,due),
 FOREIGN KEY(app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS study_due_time ON lifeos_study_due(due) WHERE NOT sent;
CREATE TABLE IF NOT EXISTS lifeos_daily_due (
 app text NOT NULL DEFAULT 'daily' CHECK(app='daily'), item text PRIMARY KEY, due timestamptz NOT NULL,
 FOREIGN KEY(app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS daily_due_time ON lifeos_daily_due(due);
CREATE INDEX IF NOT EXISTS daily_mutation_age ON lifeos_daily_mutation(stamp);
CREATE INDEX IF NOT EXISTS daily_changes ON lifeos_item(owner,changed,id) WHERE app='daily';
CREATE TABLE IF NOT EXISTS lifeos_file (
 app text NOT NULL, owner text NOT NULL, item text NOT NULL, slot text NOT NULL,
 id text NOT NULL, total bigint NOT NULL CHECK(total>0), received bigint NOT NULL DEFAULT 0 CHECK(received BETWEEN 0 AND total),
 fingerprint text NOT NULL, checksum text NOT NULL DEFAULT '', mime text NOT NULL DEFAULT '', created timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(app,id), FOREIGN KEY(app,owner,item) REFERENCES lifeos_item(app,owner,id) ON DELETE CASCADE,
 CHECK(checksum='' OR (received=total AND mime<>''))
);
CREATE INDEX IF NOT EXISTS lifeos_file_item ON lifeos_file(app,item,slot);
CREATE UNIQUE INDEX IF NOT EXISTS lifeos_pending_file ON lifeos_file(app,owner,slot,fingerprint) WHERE checksum='';
CREATE UNIQUE INDEX IF NOT EXISTS lifeos_ready_file ON lifeos_file(app,item,slot) WHERE checksum<>'';
CREATE INDEX IF NOT EXISTS lifeos_file_duplicate ON lifeos_file(app,owner,slot,checksum);
CREATE TABLE IF NOT EXISTS lifeos_file_part (
 app text NOT NULL, file_id text NOT NULL, part int NOT NULL CHECK(part>=0), sealed bytea NOT NULL,
 PRIMARY KEY(app,file_id,part), FOREIGN KEY(app,file_id) REFERENCES lifeos_file(app,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS lifeos_file_ticket (
 app text NOT NULL, session_key text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 file_id text NOT NULL, token text NOT NULL, expires timestamptz NOT NULL,
 PRIMARY KEY(app,token), FOREIGN KEY(app,file_id) REFERENCES lifeos_file(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS lifeos_file_expiry ON lifeos_file_ticket(expires);
CREATE INDEX IF NOT EXISTS lifeos_file_session ON lifeos_file_ticket(app,session_key);
CREATE OR REPLACE FUNCTION lifeos_revoke_files() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM lifeos_file_ticket WHERE session_key=OLD.session_key AND app=OLD.app;
 RETURN OLD;
END $$;
CREATE OR REPLACE TRIGGER lifeos_close_files AFTER DELETE ON lifeos_app_grant FOR EACH ROW EXECUTE FUNCTION lifeos_revoke_files();

CREATE TABLE IF NOT EXISTS lifeos_podcast_ticket(
 app text NOT NULL DEFAULT 'music' CHECK(app='music'), session_key text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 item text NOT NULL, token text PRIMARY KEY, expires timestamptz NOT NULL,
 FOREIGN KEY(app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS podcast_ticket_expiry ON lifeos_podcast_ticket(expires);
CREATE INDEX IF NOT EXISTS podcast_ticket_session ON lifeos_podcast_ticket(session_key);
-- Private podcast feed checks
ALTER TABLE lifeos_podcast_due ADD COLUMN IF NOT EXISTS state text NOT NULL DEFAULT 'complete';
INSERT INTO lifeos_podcast_due(item,due)
 SELECT id,now() FROM lifeos_item WHERE app='music' AND kind='feed' AND audience='private' ON CONFLICT DO NOTHING;

-- Public WireGuard identities only. The private key is generated by the client.
CREATE TABLE IF NOT EXISTS shield_peer (
 id text PRIMARY KEY, owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 slot integer NOT NULL UNIQUE CHECK(slot BETWEEN 2 AND 254), pub text NOT NULL UNIQUE,
 name bytea NOT NULL, profile text NOT NULL DEFAULT 'Balanced',
 created timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS shield_invite(
 proof text PRIMARY KEY, owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 expires timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS shield_audit(
 actor text NOT NULL, event text NOT NULL, subject text NOT NULL, stamp timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS shield_usage(
 peer text NOT NULL REFERENCES shield_peer(id) ON DELETE CASCADE,
 bucket timestamptz NOT NULL, rx bigint NOT NULL, tx bigint NOT NULL, PRIMARY KEY(peer,bucket)
);

ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS modules smallint NOT NULL DEFAULT 3 CHECK(modules BETWEEN 0 AND 15);
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS queries bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS blocked bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS threats bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS advertising bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS extended bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS family bigint NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS shield_audit_actor ON shield_audit(actor,stamp);
CREATE INDEX IF NOT EXISTS shield_usage_expiry ON shield_usage(bucket);
CREATE TABLE IF NOT EXISTS shield_retention(
 member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
 days integer NOT NULL CHECK(days BETWEEN 0 AND 31)
);
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS upstream text NOT NULL DEFAULT 'Automatic';
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS web_only boolean NOT NULL DEFAULT false;
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS managed boolean NOT NULL DEFAULT false;
ALTER TABLE shield_retention ADD COLUMN IF NOT EXISTS summary_days smallint NOT NULL DEFAULT 0 CHECK(summary_days IN (0,1,7));
ALTER TABLE shield_retention ADD COLUMN IF NOT EXISTS next_summary timestamptz;
CREATE TABLE IF NOT EXISTS shield_event (
 peer text NOT NULL REFERENCES shield_peer(id) ON DELETE CASCADE,
 event text NOT NULL, stamp timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(peer,stamp,event)
);
CREATE INDEX IF NOT EXISTS shield_event_expiry ON shield_event(stamp);
CREATE TABLE IF NOT EXISTS shield_sources (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 disabled smallint NOT NULL DEFAULT 0 CHECK(disabled BETWEEN 0 AND 14)
);
INSERT INTO shield_sources(singleton) VALUES(true) ON CONFLICT DO NOTHING;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS active_seconds bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_usage ADD COLUMN IF NOT EXISTS peak_rate bigint NOT NULL DEFAULT 0;
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS tor_tcp boolean NOT NULL DEFAULT false;
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS family_dns boolean NOT NULL DEFAULT false;
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS services smallint NOT NULL DEFAULT 0 CHECK(services BETWEEN 0 AND 15);

CREATE TABLE IF NOT EXISTS lifeos_storage_limit (app text PRIMARY KEY, limit_mb integer NOT NULL CHECK(limit_mb BETWEEN 1 AND 1048576));

CREATE TABLE IF NOT EXISTS lifeos_seen_updates (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 version text NOT NULL,
 seen_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(member,version)
);

CREATE TABLE IF NOT EXISTS lifeos_playing(member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,item text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,session_key text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,playing boolean NOT NULL,changed timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(member,item));
CREATE INDEX IF NOT EXISTS lifeos_playing_recent ON lifeos_playing(member,changed DESC) WHERE playing;

-- Mesh has no message or transcript storage. Key changes invalidate all grants.
CREATE TABLE IF NOT EXISTS mesh_device (
 peer text PRIMARY KEY REFERENCES shield_peer(id) ON DELETE CASCADE,
 chat_key text UNIQUE NOT NULL, created timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS mesh_link (
 id text PRIMARY KEY, src text NOT NULL REFERENCES mesh_device(peer) ON DELETE CASCADE,
 dst text NOT NULL REFERENCES mesh_device(peer) ON DELETE CASCADE,
 protocol text NOT NULL CHECK(protocol IN ('tcp','udp')),
 port int NOT NULL CHECK(port BETWEEN 1024 AND 65535),
 accepted boolean NOT NULL DEFAULT false,
 expires timestamptz NOT NULL, CHECK(src<>dst)
);
CREATE UNIQUE INDEX IF NOT EXISTS mesh_pair ON mesh_link(least(src,dst),greatest(src,dst),protocol,port);
CREATE INDEX IF NOT EXISTS mesh_expiry ON mesh_link(expires);
ALTER TABLE shield_peer ADD COLUMN IF NOT EXISTS mesh_only boolean NOT NULL DEFAULT false;
CREATE OR REPLACE VIEW mesh_eligible AS
 SELECT d.id,d.owner,d.slot,d.name,d.pub,m.name AS person,x.chat_key,d.mesh_only
 FROM shield_peer d JOIN members m ON m.id=d.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=d.owner
 LEFT JOIN lifeos_app_policy p ON p.app='mesh' AND p.member=d.owner
 LEFT JOIN lifeos_app_policy s ON s.app='shield' AND s.member=d.owner
 LEFT JOIN mesh_device x ON x.peer=d.id
 WHERE NOT coalesce(l.restricted,false) AND NOT d.managed AND NOT d.web_only
 AND (m.role='owner' OR (coalesce(p.enabled,true) AND (d.mesh_only OR coalesce(s.enabled,true))));

-- Daily and Health share a single UTC-day inference ledger. No prompt or response text.
CREATE TABLE IF NOT EXISTS lifeos_inference_budget (
 utc_day date NOT NULL, member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 neurons integer NOT NULL CHECK(neurons>=0), requests integer NOT NULL,
 PRIMARY KEY(utc_day,member)
);


CREATE TABLE IF NOT EXISTS lifeos_preference_snapshot (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 id text NOT NULL, created timestamptz NOT NULL DEFAULT now(), payload bytea NOT NULL,
 PRIMARY KEY(member,id)
);


-- One encrypted chunk per UTC day. No roll-off. Session grants permit upload only.
CREATE TABLE IF NOT EXISTS lifeos_route_day (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 day bigint NOT NULL, payload bytea NOT NULL, PRIMARY KEY(member,day)
);
CREATE TABLE IF NOT EXISTS lifeos_route_index (
 member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
 revision bigint NOT NULL DEFAULT 1,
 places bytea
);
CREATE TABLE IF NOT EXISTS lifeos_route_writer (
 session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
 proof text NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS lifeos_route_cleared (
 member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE, cleared_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS lifeos_saved_reference (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL, item text NOT NULL, tags bytea NOT NULL,
 changed timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(member,app,item)
);

-- Short, sealed personal audio passages. Removing the original also removes its sound.
CREATE TABLE IF NOT EXISTS lifeos_listen (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL, item text, proof text NOT NULL, clip bytea NOT NULL,
 created timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (member,proof),
 FOREIGN KEY (app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS lifeos_listen_created ON lifeos_listen(member,created DESC);
CREATE INDEX IF NOT EXISTS lifeos_listen_item ON lifeos_listen(app,item);
CREATE TABLE IF NOT EXISTS lifeos_listen_position (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL, item text NOT NULL, proof text NOT NULL, passage int NOT NULL,
 PRIMARY KEY (member,proof),
 FOREIGN KEY (app,item) REFERENCES lifeos_item(app,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS lifeos_listen_position_item ON lifeos_listen_position(app,item);
ALTER TABLE lifeos_listen_position ADD COLUMN IF NOT EXISTS offset_ms integer NOT NULL DEFAULT 0;
ALTER TABLE lifeos_listen_position ADD COLUMN IF NOT EXISTS voice text NOT NULL DEFAULT '';
ALTER TABLE lifeos_listen_position ADD COLUMN IF NOT EXISTS played_at bigint NOT NULL DEFAULT 0;
ALTER TABLE lifeos_listen_position ADD COLUMN IF NOT EXISTS narration_anchor text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS food_label_catalog (
 code text PRIMARY KEY, item jsonb NOT NULL, search text NOT NULL,
 checked timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE food_label_catalog ADD COLUMN IF NOT EXISTS photo_id text;
ALTER TABLE food_label_catalog ADD COLUMN IF NOT EXISTS photo_data bytea;

-- Each journal day may include multiple encrypted entries. Deleting the media
-- attachment also drops the pending job or its sealed transcription.
CREATE INDEX IF NOT EXISTS diary_days ON lifeos_item(owner,parent DESC)
 WHERE app='diary' AND kind='entry' AND audience='private';
CREATE TABLE IF NOT EXISTS lifeos_diary_transcription (
 app text NOT NULL DEFAULT 'diary' CHECK(app='diary'),
 owner text NOT NULL, media text PRIMARY KEY,
 status text NOT NULL CHECK(status IN ('queued','working','failed','ready')),
 available timestamptz NOT NULL DEFAULT now(),
 lease text NOT NULL DEFAULT '', sealed bytea,
 FOREIGN KEY(app,owner,media) REFERENCES lifeos_item(app,owner,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS diary_queue ON lifeos_diary_transcription(available)
 WHERE status IN ('queued','working');

-- Erasure boundaries contain no record payloads. New device imports cannot
-- restore earlier cumulative samples or previously submitted offline drafts.
CREATE TABLE IF NOT EXISTS lifeos_privacy_clear (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 scope text NOT NULL, cleared timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(member,scope)
);
CREATE TABLE IF NOT EXISTS lifeos_privacy_tombstone (
 member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL, item text NOT NULL, PRIMARY KEY(member,app,item)
);
