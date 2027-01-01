-- This namespace has no foreign keys to the ledger. Deactivating a member
-- removes access while preserving the household's existing data.
CREATE TABLE IF NOT EXISTS cinema_access(
 member text PRIMARY KEY REFERENCES members(id),
 enabled boolean NOT NULL DEFAULT true, max_age int NOT NULL DEFAULT 18 CHECK(max_age BETWEEN 0 AND 18),
 quota_mb int NOT NULL DEFAULT 2048 CHECK(quota_mb BETWEEN 1 AND 1048576),
 version int NOT NULL DEFAULT 1
);
-- Preserve configured member allowances when upgrading. Unconfigured accounts have no quota.
ALTER TABLE cinema_access ADD COLUMN IF NOT EXISTS unlimited boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS cinema_private(
 member text PRIMARY KEY REFERENCES members(id),
 pattern bytea NOT NULL, pin text NOT NULL, recovery bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS cinema_grant(
 session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
 member text NOT NULL REFERENCES cinema_private(member) ON DELETE CASCADE,
 proof text UNIQUE NOT NULL, expires timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS cinema_objects(
 id text PRIMARY KEY, owner text NOT NULL REFERENCES members(id),
 concealed boolean NOT NULL, share boolean NOT NULL DEFAULT false,
 age int NOT NULL DEFAULT 18 CHECK(age BETWEEN 0 AND 18),
 purpose text NOT NULL CHECK(purpose IN ('video','poster','backdrop','captions','audio')),
 state text NOT NULL CHECK(state IN ('pending','ready','removed','checking')),
 version int NOT NULL DEFAULT 1, media_type text NOT NULL DEFAULT '',
 bytes bigint NOT NULL CHECK(bytes > 0), received bigint NOT NULL DEFAULT 0 CHECK(received BETWEEN 0 AND bytes),
 metadata bytea NOT NULL, checksum text NOT NULL DEFAULT '', fingerprint text NOT NULL,
 created timestamptz NOT NULL DEFAULT now(), changed timestamptz NOT NULL DEFAULT now(),
 CHECK(NOT (concealed AND share))
);
CREATE INDEX IF NOT EXISTS cinema_library ON cinema_objects(owner,concealed,state,created DESC);
CREATE TABLE IF NOT EXISTS cinema_attachments(
 parent text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 asset text NOT NULL REFERENCES cinema_objects(id) ON DELETE RESTRICT,
 PRIMARY KEY(parent,asset)
);
CREATE INDEX IF NOT EXISTS cinema_asset ON cinema_attachments(asset);
CREATE INDEX IF NOT EXISTS cinema_household ON cinema_objects(created DESC) WHERE share AND state='ready';
CREATE INDEX IF NOT EXISTS cinema_existing ON cinema_objects(owner,concealed,purpose,checksum);
CREATE UNIQUE INDEX IF NOT EXISTS cinema_pending ON cinema_objects(owner,concealed,purpose,fingerprint) WHERE state='pending';
CREATE TABLE IF NOT EXISTS cinema_chunks(
 object_id text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 part int NOT NULL, data bytea NOT NULL, PRIMARY KEY(object_id,part)
);
CREATE TABLE IF NOT EXISTS cinema_personal(
 member text NOT NULL REFERENCES members(id), object_id text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 details bytea NOT NULL, touched timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(member,object_id)
);
CREATE TABLE IF NOT EXISTS cinema_play_intervals(
 member text NOT NULL, object_id text NOT NULL, since_ms bigint NOT NULL, until_ms bigint NOT NULL,
 FOREIGN KEY(member,object_id) REFERENCES cinema_personal(member,object_id) ON DELETE CASCADE,
 PRIMARY KEY(member,object_id,since_ms), CHECK (until_ms>since_ms)
);
CREATE INDEX IF NOT EXISTS cinema_intervals_member_time ON cinema_play_intervals(member,until_ms);
CREATE TABLE IF NOT EXISTS cinema_streams(
 token text PRIMARY KEY, session_key text NOT NULL REFERENCES sessions(digest) ON DELETE CASCADE,
 object_id text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 parent text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 proof text NOT NULL, expires timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS cinema_stream_session ON cinema_streams(session_key);
CREATE INDEX IF NOT EXISTS cinema_stream_expiry ON cinema_streams(expires);
CREATE OR REPLACE FUNCTION cinema_revoke() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.app='cinema' THEN
  DELETE FROM cinema_streams WHERE session_key=OLD.session_key;
  DELETE FROM cinema_grant WHERE session_key=OLD.session_key;
 END IF;
 RETURN OLD;
END $$;
CREATE OR REPLACE TRIGGER cinema_guard AFTER DELETE ON lifeos_app_grant FOR EACH ROW EXECUTE FUNCTION cinema_revoke();
CREATE TABLE IF NOT EXISTS cinema_renders(
 id text PRIMARY KEY, object_id text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
 profile text NOT NULL CONSTRAINT cinema_renders_profile_v2 CHECK(profile IN ('copy','360p','480p','720p','1080p')),
 state text NOT NULL CHECK(state IN ('queued','working','failed','ready')),
 ticket text NOT NULL, session_key text NOT NULL, started timestamptz NOT NULL DEFAULT now(),
 bytes bigint NOT NULL DEFAULT 0, UNIQUE(object_id,profile)
);
DO $$
BEGIN
 IF NOT EXISTS(SELECT FROM pg_constraint WHERE conrelid='cinema_renders'::regclass AND conname='cinema_renders_profile_v2') THEN
  ALTER TABLE cinema_renders DROP CONSTRAINT IF EXISTS cinema_renders_profile_check;
  ALTER TABLE cinema_renders ADD CONSTRAINT cinema_renders_profile_v2 CHECK(profile IN ('copy','360p','480p','720p','1080p'));
 END IF;
END $$;
CREATE TABLE IF NOT EXISTS cinema_segments(
 render text NOT NULL REFERENCES cinema_renders(id) ON DELETE CASCADE,
 part int NOT NULL, seconds double precision NOT NULL CHECK(seconds>0 AND seconds<=60),
 data bytea NOT NULL, PRIMARY KEY(render,part)
);
-- Names are sealed with the member's library key. A shared video never shares
-- the owner's private collection, its ordering, or the transfer identifier.
CREATE TABLE IF NOT EXISTS cinema_stage_cleanup(
 owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 collection text NOT NULL, PRIMARY KEY(owner,collection)
);
ALTER TABLE cinema_stage_cleanup ADD COLUMN IF NOT EXISTS keep_files boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS cinema_collections(
    id text PRIMARY KEY, owner text NOT NULL REFERENCES members(id),
    name bytea NOT NULL, revision int NOT NULL DEFAULT 1,
    custom_order boolean NOT NULL DEFAULT false, phase text NOT NULL DEFAULT 'adding', skipped int NOT NULL DEFAULT 0,
    changed timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS cinema_collections_member ON cinema_collections(owner, changed DESC);
CREATE TABLE IF NOT EXISTS cinema_collection_items(
    collection text NOT NULL REFERENCES cinema_collections(id) ON DELETE CASCADE,
    item text NOT NULL REFERENCES cinema_objects(id) ON DELETE CASCADE,
    position int NOT NULL, PRIMARY KEY(collection,item)
);
CREATE INDEX IF NOT EXISTS cinema_collection_item ON cinema_collection_items(item);
ALTER TABLE cinema_collections ADD COLUMN IF NOT EXISTS cover bytea;
CREATE OR REPLACE VIEW cinema_storage AS
 SELECT owner,concealed,bytes FROM cinema_objects
 UNION ALL SELECT o.owner,o.concealed,r.bytes FROM cinema_renders r JOIN cinema_objects o ON o.id=r.object_id
 UNION ALL SELECT owner,false,octet_length(cover)::bigint FROM cinema_collections WHERE cover IS NOT NULL;

-- Regenerable metadata cache. Search keys are HMACs, payloads are sealed.
CREATE TABLE IF NOT EXISTS cinema_catalog_cache(
 owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 key text NOT NULL, payload bytea NOT NULL, expires timestamptz NOT NULL,
 updated timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(owner,key)
);

-- Reversible library layout. No legacy membership, object or progress row
-- is repurposed by the organizer. Only deliberate overrides are persisted.
CREATE TABLE IF NOT EXISTS cinema_layouts (
 owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 concealed boolean NOT NULL, revision integer NOT NULL DEFAULT 1, payload bytea NOT NULL,
 PRIMARY KEY(owner,concealed)
);
CREATE TABLE IF NOT EXISTS cinema_art (
 owner text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 concealed boolean NOT NULL, id text NOT NULL, image bytea NOT NULL,
 PRIMARY KEY(owner,concealed,id)
);
CREATE OR REPLACE VIEW cinema_storage AS
 SELECT owner,concealed,bytes FROM cinema_objects
 UNION ALL SELECT o.owner,o.concealed,r.bytes FROM cinema_renders r JOIN cinema_objects o ON o.id=r.object_id
 UNION ALL SELECT owner,false,octet_length(cover)::bigint FROM cinema_collections WHERE cover IS NOT NULL
 UNION ALL SELECT owner,concealed,octet_length(image)::bigint FROM cinema_art;
CREATE TABLE IF NOT EXISTS cinema_private_frames(
 item text PRIMARY KEY REFERENCES cinema_objects(id) ON DELETE CASCADE,
 image bytea, due timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS cinema_frame_candidates ON cinema_objects(created DESC) WHERE concealed AND purpose='video' AND state='ready';
CREATE TABLE IF NOT EXISTS cinema_caption_jobs (
 item text PRIMARY KEY REFERENCES cinema_objects(id) ON DELETE CASCADE,
 revision integer NOT NULL DEFAULT 0, attempts integer NOT NULL DEFAULT 0, state text NOT NULL DEFAULT 'queued',
 due timestamptz NOT NULL DEFAULT now(), checked timestamptz
);
CREATE INDEX IF NOT EXISTS cinema_caption_schedule ON cinema_caption_jobs(due);
