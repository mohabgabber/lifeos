-- Snapshot results are append-only and scoped to the member and audience.
-- The worker tracks the earliest unfinished household day. Corrections can
-- move this cursor back, but never discard previous results.
CREATE TABLE IF NOT EXISTS finance_snapshot_cursor (
  singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
  next_day date NOT NULL
);
INSERT INTO finance_snapshot_cursor(next_day) VALUES ('1900-01-01') ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS finance_daily_snapshots (
  member text NOT NULL REFERENCES members(id),
  scope text NOT NULL CHECK(scope IN ('mine','household')),
  day date NOT NULL,
  mode text NOT NULL CHECK(mode IN ('recorded','corrected')),
  revision integer NOT NULL CHECK(revision>0),
  published_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  fingerprint text NOT NULL,
  result jsonb NOT NULL,
  event_ids bigint[] NOT NULL,
  PRIMARY KEY(member,scope,day,mode,revision)
);
CREATE OR REPLACE TRIGGER protect_snapshots BEFORE UPDATE OR DELETE ON finance_daily_snapshots
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
ALTER TABLE finance_daily_snapshots ADD COLUMN IF NOT EXISTS certificate_events bigint[] NOT NULL DEFAULT '{}';
ALTER TABLE finance_daily_snapshots ADD COLUMN IF NOT EXISTS equity_events bigint[] NOT NULL DEFAULT '{}';

CREATE OR REPLACE FUNCTION queue_snapshot(first_day date) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF first_day IS NOT NULL THEN
    -- Serialize with a concurrent worker even if its cursor is currently
    -- on this very date. Avoid rewriting the cursor on every imported bar.
    PERFORM 1 FROM finance_snapshot_cursor FOR UPDATE;
    UPDATE finance_snapshot_cursor SET next_day=first_day WHERE next_day>first_day;
  END IF;
END $$;
CREATE OR REPLACE FUNCTION mark_movement_day() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE first_day date;
BEGIN
  IF TG_OP<>'INSERT' AND OLD.body->>'kind' IN ('expense','income','transfer','account') THEN
    first_day := (OLD.body->>'date')::date;
  END IF;
  IF TG_OP<>'DELETE' AND NEW.body->>'kind' IN ('expense','income','transfer','account') THEN
    first_day := least(first_day,(NEW.body->>'date')::date);
  END IF;
  -- Changes to audience can change access to every previous snapshot.
  IF TG_OP='DELETE' AND OLD.body->>'kind' IN ('account','stock','certificate','gold','silver')
     OR TG_OP='UPDATE' AND (OLD.body->>'visibility',OLD.body->>'memberId') IS DISTINCT FROM
                             (NEW.body->>'visibility',NEW.body->>'memberId') THEN
    first_day := DATE '1900-01-01';
  END IF;
  PERFORM queue_snapshot(first_day);
  RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER rebuild_movement AFTER INSERT OR UPDATE OR DELETE ON entries
 FOR EACH ROW EXECUTE FUNCTION mark_movement_day();
CREATE OR REPLACE FUNCTION mark_certificate_day() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM queue_snapshot(NEW.day);
  RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER rebuild_certificate AFTER INSERT ON finance_certificate_event
 FOR EACH ROW EXECUTE FUNCTION mark_certificate_day();
CREATE OR REPLACE TRIGGER rebuild_equity AFTER INSERT ON finance_equity_event
 FOR EACH ROW EXECUTE FUNCTION mark_certificate_day();
CREATE OR REPLACE FUNCTION mark_price_day() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE first_day date;
BEGIN
  -- A session can open on the preceding UTC date. Begin conservatively
  -- before that date so all household time zones are covered.
  SELECT (min(observed_at) AT TIME ZONE 'UTC')::date - 1 INTO first_day FROM incoming WHERE basis='raw';
  PERFORM queue_snapshot(first_day);
  RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER rebuild_price AFTER INSERT ON finance_prices
 REFERENCING NEW TABLE AS incoming FOR EACH STATEMENT EXECUTE FUNCTION mark_price_day();
