CREATE TABLE IF NOT EXISTS household (
  singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
  name text NOT NULL, currency text NOT NULL,
  quotes jsonb NOT NULL DEFAULT '{}', overrides jsonb NOT NULL DEFAULT '{}',
  quoted_at timestamptz, checked_at timestamptz, due_check date
);
CREATE TABLE IF NOT EXISTS members (
  id text PRIMARY KEY, email text NOT NULL UNIQUE, name text NOT NULL,
  hash text NOT NULL, role text NOT NULL CHECK(role IN ('owner','member')),
  active boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX IF NOT EXISTS only_one_owner ON members(role) WHERE role='owner';
CREATE TABLE IF NOT EXISTS sessions (
  digest text PRIMARY KEY, member text NOT NULL REFERENCES members, expires timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS by_session_member ON sessions(member);
CREATE TABLE IF NOT EXISTS links (
  id text PRIMARY KEY, digest text NOT NULL UNIQUE, kind text NOT NULL,
  email text NOT NULL, expires timestamptz NOT NULL, UNIQUE(email,kind)
);
-- Retire any unexpired password-recovery links from earlier releases.
DELETE FROM links WHERE kind='reset';
CREATE TABLE IF NOT EXISTS entries (
  id text PRIMARY KEY, owner text NOT NULL REFERENCES members, body jsonb NOT NULL,
  created timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS uploads (
  id text PRIMARY KEY, owner text NOT NULL REFERENCES members, name text NOT NULL,
  data bytea NOT NULL, mime text NOT NULL, created timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS request_keys (
  member text NOT NULL REFERENCES members, key text NOT NULL, fingerprint text NOT NULL,
  record text NOT NULL, created timestamptz DEFAULT now(), PRIMARY KEY(member,key)
);
CREATE TABLE IF NOT EXISTS limits (
  bucket text PRIMARY KEY, hits int NOT NULL, expires timestamptz NOT NULL
);

-- Shared across workers and positions. Application responses are always
-- projected by visible record ID, never by exposing these tables directly.
CREATE INDEX IF NOT EXISTS tracked_stocks ON entries ((body->>'market'),(body->>'ticker'))
    WHERE body->>'kind'='stock' AND body ? 'market';
CREATE TABLE IF NOT EXISTS stock_prices (
  market text NOT NULL, ticker text NOT NULL,
  price text, as_of timestamptz, checked_at timestamptz NOT NULL,
  next_check timestamptz NOT NULL, failed boolean NOT NULL DEFAULT false,
  PRIMARY KEY (market,ticker)
);
ALTER TABLE stock_prices ADD COLUMN IF NOT EXISTS daily boolean NOT NULL DEFAULT false;
ALTER TABLE stock_prices ADD COLUMN IF NOT EXISTS sell_price text;
CREATE TABLE IF NOT EXISTS stock_limits (
  market text PRIMARY KEY, next_batch timestamptz NOT NULL,
  window_start timestamptz NOT NULL, calls int NOT NULL
);
