-- Keep initialization and financial history independent from disposable caches.
CREATE TABLE IF NOT EXISTS installation (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  initialized_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
INSERT INTO installation SELECT true,clock_timestamp()
  WHERE EXISTS (SELECT FROM household) OR EXISTS (SELECT FROM members)
  ON CONFLICT DO NOTHING;
CREATE OR REPLACE FUNCTION mark_initialized() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO installation DEFAULT VALUES;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER initialize_once BEFORE INSERT ON household
  FOR EACH ROW EXECUTE FUNCTION mark_initialized();

CREATE TABLE IF NOT EXISTS finance_watch (
  member text REFERENCES members, venue text NOT NULL, ticker text NOT NULL,
  added_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (member,venue,ticker)
);
CREATE INDEX IF NOT EXISTS finance_watch_instrument ON finance_watch(venue,ticker);

-- Day is the venue session date. Observations and imported daily bars are
-- distinct. Only actual bars may carry O/H/L/V. Decimal precision is preserved.
CREATE TABLE IF NOT EXISTS finance_prices (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  listing text NOT NULL, source text NOT NULL, basis text NOT NULL CHECK (basis IN ('raw','adjusted')),
  observed_at timestamptz NOT NULL, day date NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  quality text NOT NULL CHECK (quality IN ('observed','daily','imported','manual','removed')),
  revision int NOT NULL DEFAULT 1 CHECK (revision>0), supersedes bigint REFERENCES finance_prices,
  close numeric, sell numeric CHECK (sell>0), opening numeric, high numeric, low numeric, volume numeric,
  actor text REFERENCES members,
  CHECK ((quality='removed' AND close IS NULL) OR (quality<>'removed' AND close IS NOT NULL AND close>0)),
  CHECK ((opening IS NULL AND high IS NULL AND low IS NULL AND volume IS NULL) OR
         (quality='imported' AND opening IS NOT NULL AND high IS NOT NULL AND low IS NOT NULL
           AND low>0 AND low<=LEAST(opening,close) AND high>=GREATEST(opening,close) AND (volume IS NULL OR volume>=0))),
  UNIQUE(listing,source,basis,observed_at,revision)
);
CREATE INDEX IF NOT EXISTS finance_price_range ON finance_prices(listing,basis,day DESC,observed_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS finance_price_asof ON finance_prices(listing,observed_at DESC,recorded_at DESC);
CREATE INDEX IF NOT EXISTS finance_shared_catalog ON finance_prices(listing)
  WHERE listing LIKE 'FX-%' OR quality='imported';
CREATE OR REPLACE FUNCTION reject_history_edits() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'Add a revision instead of replacing financial history' USING ERRCODE='23514';
END $$;
CREATE OR REPLACE TRIGGER immutable_prices BEFORE UPDATE OR DELETE ON finance_prices
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();

-- Serialize writers per series. A repeated event does not replace or duplicate
-- the existing row. A changed payload links to the prior version of that event.
CREATE OR REPLACE FUNCTION retain_price(
  symbol text, provider text, adjustment text, stamp timestamptz, session_day date, kind text,
  last_price numeric, ask numeric DEFAULT NULL, first_price numeric DEFAULT NULL,
  top numeric DEFAULT NULL, bottom numeric DEFAULT NULL, units numeric DEFAULT NULL,
  author text DEFAULT NULL, preview boolean DEFAULT false
) RETURNS text LANGUAGE plpgsql AS $$
DECLARE prior finance_prices%ROWTYPE;
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended(symbol, 92000));
  SELECT * INTO prior FROM finance_prices
    WHERE listing=symbol AND source=provider AND basis=adjustment AND observed_at=stamp
    ORDER BY revision DESC LIMIT 1;
  IF FOUND AND ROW(prior.close,prior.sell,prior.opening,prior.high,prior.low,prior.volume,prior.quality)
    IS NOT DISTINCT FROM ROW(last_price,ask,first_price,top,bottom,units,kind) THEN
    RETURN 'unchanged';
  END IF;
  IF NOT preview THEN
    INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close,sell,opening,high,low,volume,actor,revision,supersedes)
    VALUES(symbol,provider,adjustment,stamp,session_day,kind,last_price,ask,first_price,top,bottom,units,author,coalesce(prior.revision,0)+1,prior.id);
  END IF;
  RETURN CASE WHEN prior.id IS NULL THEN 'added' ELSE 'correction' END;
END $$;

-- Existing cache rows supply one real observation, never invented history.
CREATE OR REPLACE FUNCTION retain_quote(q stock_prices) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF q.as_of IS NULL OR q.price IS NULL THEN RETURN; END IF;
  PERFORM retain_price(q.market||'-'||q.ticker,
    CASE WHEN q.market='EGX' THEN 'EGX MCP' WHEN q.market='METALS' THEN 'iSagha · EGX MCP'
         WHEN q.daily THEN 'StocksScores · Daily snapshot' ELSE 'StocksScores' END,
    'raw',q.as_of,(q.as_of AT TIME ZONE CASE WHEN q.daily THEN 'UTC' WHEN q.market='US' THEN 'America/New_York' ELSE 'Africa/Cairo' END)::date,
    CASE WHEN q.daily THEN 'daily' ELSE 'observed' END,q.price::numeric,q.sell_price::numeric);
END $$;
CREATE OR REPLACE FUNCTION capture_stock() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.archive_allowed THEN PERFORM retain_quote(NEW); END IF;
  RETURN NEW;
END $$;
-- Explicit imports and the pre-upgrade household cache are independent of
-- the refresh worker. The worker passes its archival decision on each write.
ALTER TABLE stock_prices ADD COLUMN IF NOT EXISTS archive_allowed boolean NOT NULL DEFAULT true;
CREATE OR REPLACE TRIGGER save_observation BEFORE INSERT OR UPDATE OF price,as_of,sell_price,daily ON stock_prices
  FOR EACH ROW EXECUTE FUNCTION capture_stock();

CREATE OR REPLACE FUNCTION retain_rates(base text, rates jsonb, stamp timestamptz, manual boolean, previous jsonb)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE item record;
BEGIN
  IF stamp IS NULL THEN RETURN; END IF;
  FOR item IN SELECT key,value FROM jsonb_each_text(rates) WHERE key<>base ORDER BY key LOOP
    IF manual AND previous->>item.key IS NOT DISTINCT FROM item.value THEN CONTINUE; END IF;
    PERFORM retain_price('FX-'||item.key||'-'||base,CASE WHEN manual THEN 'Household override' ELSE 'Frankfurter' END,
      'raw',stamp,(stamp AT TIME ZONE 'UTC')::date,CASE WHEN manual THEN 'manual' ELSE 'observed' END,item.value::numeric);
  END LOOP;
  IF manual THEN
    FOR item IN SELECT key FROM jsonb_each_text(previous) WHERE NOT rates ? key ORDER BY key LOOP
      PERFORM retain_price('FX-'||item.key||'-'||base,'Household override','raw',stamp,(stamp AT TIME ZONE 'UTC')::date,'removed',NULL);
    END LOOP;
  END IF;
END $$;
CREATE OR REPLACE FUNCTION capture_rates() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.quoted_at IS DISTINCT FROM OLD.quoted_at OR NEW.quotes IS DISTINCT FROM OLD.quotes THEN
    PERFORM retain_rates(NEW.currency,NEW.quotes,NEW.quoted_at,false,'{}');
  END IF;
  IF NEW.overrides IS DISTINCT FROM OLD.overrides THEN
    PERFORM retain_rates(NEW.currency,NEW.overrides,clock_timestamp(),true,OLD.overrides);
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER save_rates BEFORE UPDATE OF quotes,quoted_at,overrides ON household
  FOR EACH ROW EXECUTE FUNCTION capture_rates();

-- The migration baseline is the first instant for which all account versions
-- are knowable. Never project a later edit or newly entered price into the past.
CREATE TABLE IF NOT EXISTS finance_history_start (
  singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), started timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS finance_entry_versions (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, entry text NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(), body jsonb
);
CREATE INDEX IF NOT EXISTS finance_version_time ON finance_entry_versions(entry,recorded_at DESC,seq DESC);
CREATE OR REPLACE TRIGGER immutable_versions BEFORE UPDATE OR DELETE ON finance_entry_versions
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
CREATE OR REPLACE FUNCTION capture_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='DELETE' THEN
    INSERT INTO finance_entry_versions(entry,recorded_at) VALUES(OLD.id,statement_timestamp());
    RETURN OLD;
  END IF;
  INSERT INTO finance_entry_versions(entry,body,recorded_at) VALUES(NEW.id,NEW.body,statement_timestamp());
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER version_entry AFTER INSERT OR UPDATE OR DELETE ON entries
  FOR EACH ROW EXECUTE FUNCTION capture_entry();
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM finance_history_start) THEN
    PERFORM retain_quote(p) FROM stock_prices p WHERE as_of IS NOT NULL AND price IS NOT NULL ORDER BY market,ticker;
    PERFORM retain_rates(currency,quotes,quoted_at,false,'{}') FROM household;
    PERFORM retain_rates(currency,overrides,clock_timestamp(),true,'{}') FROM household;
    INSERT INTO finance_entry_versions(entry,body) SELECT id,body FROM entries;
    INSERT INTO finance_history_start DEFAULT VALUES;
  END IF;
END $$;

-- This directory contains public issuer information only. Keep removed listings
-- addressable for saved studies. No private watchlist makes a vendor request.
CREATE TABLE IF NOT EXISTS market_directory(
 id text COLLATE "C" PRIMARY KEY, venue text NOT NULL, ticker text NOT NULL,
 name text NOT NULL, region text NOT NULL, currency text NOT NULL, zone text NOT NULL,
 active boolean NOT NULL DEFAULT true);
CREATE INDEX IF NOT EXISTS market_directory_venue ON market_directory(venue,id) WHERE active;
CREATE TABLE IF NOT EXISTS market_service(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), paused boolean NOT NULL DEFAULT false,
 checked timestamptz, refreshed timestamptz, count integer DEFAULT 0 NOT NULL, venues jsonb NOT NULL DEFAULT '{}',
 resume_at timestamptz, last_job timestamptz, usage_date date, used int NOT NULL DEFAULT 0);
INSERT INTO market_service DEFAULT VALUES ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS market_imports(
 id text NOT NULL, basis text NOT NULL CHECK(basis IN ('raw','adjusted')),
 requested timestamptz, due timestamptz NOT NULL DEFAULT now(), status text NOT NULL DEFAULT 'Queued',
 updated timestamptz, PRIMARY KEY(id,basis));
CREATE INDEX IF NOT EXISTS market_imports_pending ON market_imports(due);
