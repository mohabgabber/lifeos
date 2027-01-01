-- Equity events have their own member-scoped retry keys. Existing manual
-- positions stay independent; nothing is inferred from their current price.
CREATE TABLE IF NOT EXISTS finance_equity_event (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id text NOT NULL UNIQUE,
  position_id text NOT NULL REFERENCES entries(id),
  account_id text NOT NULL REFERENCES entries(id),
  cash_entry text UNIQUE REFERENCES entries(id),
  owner text NOT NULL REFERENCES members(id),
  day date NOT NULL,
  recorded_at timestamptz NOT NULL,
  body jsonb NOT NULL,
  position_body jsonb NOT NULL,
  reverses text GENERATED ALWAYS AS (body->>'reverses') STORED UNIQUE,
  key_hash text NOT NULL,
  fingerprint text NOT NULL,
  UNIQUE(owner,key_hash),
  UNIQUE(position_id,id),
  FOREIGN KEY(position_id,reverses) REFERENCES finance_equity_event(position_id,id),
  CHECK (reverses IS DISTINCT FROM id),
  CHECK (body ?& ARRAY['id','date','kind','cash','realized','quantityAfter','costAfter']),
  CHECK (id=body->>'id' AND day=(body->>'date')::date),
  CHECK (body->>'kind' IN ('buy','sell','dividend','split','reverse')),
  CHECK ((body->>'kind'='reverse') = (reverses IS NOT NULL)),
  CHECK ((cash_entry IS NULL) = ((body->>'cash')::numeric=0)),
  CHECK (position_id=position_body->>'id' AND owner=position_body->>'owner' AND account_id=position_body->>'accountId'),
  CONSTRAINT funded_position_type CHECK (position_body->>'kind' IN ('stock','gold','silver') AND position_body->>'subtype'='brokerage'),
  CHECK (body->>'quantityAfter'=position_body->>'quantity' AND (body->>'quantityAfter')::numeric>=0),
  CHECK (body->>'costAfter'=position_body->>'cost' AND (body->>'costAfter')::numeric>=0)
);
-- Older installations have an automatically named stock-only check.
DO $upgrade$
DECLARE old_check text;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='finance_equity_event'::regclass AND conname='funded_position_type') THEN
  SELECT conname INTO STRICT old_check FROM pg_constraint
   WHERE conrelid='finance_equity_event'::regclass AND contype='c'
   AND pg_get_constraintdef(oid) LIKE '%position_body%kind%stock%subtype%brokerage%';
  EXECUTE format('ALTER TABLE finance_equity_event DROP CONSTRAINT %I',old_check);
  ALTER TABLE finance_equity_event ADD CONSTRAINT funded_position_type CHECK (position_body->>'kind' IN ('stock','gold','silver') AND position_body->>'subtype'='brokerage');
 END IF;
END
$upgrade$;
CREATE INDEX IF NOT EXISTS equity_events_by_date ON finance_equity_event(position_id,day DESC,seq DESC);
CREATE INDEX IF NOT EXISTS equity_funding_accounts ON finance_equity_event(account_id);
CREATE OR REPLACE TRIGGER immutable_equity_events BEFORE UPDATE OR DELETE ON finance_equity_event
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();

-- An order and its cash leg share a recorded instant. A later reversal is a
-- new event on its effective day, never a rewrite of an earlier holding.
CREATE OR REPLACE FUNCTION finance_equity_record(position_id text, as_of_day text, known_at timestamptz)
RETURNS jsonb LANGUAGE sql STABLE AS $$
  SELECT (v.position_body - 'visibility' - 'memberId') ||
         jsonb_strip_nulls(jsonb_build_object('visibility',e.body->>'visibility','memberId',e.body->>'memberId'))
  FROM finance_equity_event v JOIN entries e ON e.id=v.position_id AND e.owner=v.owner
  WHERE v.position_id=$1 AND v.day<=$2::date AND v.recorded_at<=$3
  ORDER BY v.day DESC,v.seq DESC LIMIT 1
$$;

CREATE OR REPLACE FUNCTION check_equity_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS(SELECT FROM finance_equity_event WHERE position_id=NEW.position_id AND day>NEW.day) THEN
    RAISE EXCEPTION 'Out of order equity event' USING ERRCODE='23514';
  END IF;
  IF NEW.cash_entry IS NOT NULL AND NOT EXISTS(
    SELECT FROM entries c WHERE c.id=NEW.cash_entry AND c.owner=NEW.owner
      AND c.body->>'sourceId'=NEW.position_id AND c.body->>'accountId'=NEW.account_id
      AND c.body->>'currency'=NEW.position_body->>'currency'
      AND c.body->>'date'=NEW.body->>'date' AND c.body->>'kind' IN ('income','expense')
      AND (c.body->>'amount')::numeric * CASE WHEN c.body->>'kind'='expense' THEN -1 ELSE 1 END=(NEW.body->>'cash')::numeric
  ) THEN
    RAISE EXCEPTION 'Equity event and cash movement disagree' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER equity_event_guard BEFORE INSERT ON finance_equity_event
  FOR EACH ROW EXECUTE FUNCTION check_equity_event();

-- Narrowing an account grant must still be able to narrow all of its
-- children. Neither a legacy record edit nor a removal may rewrite a trade.
CREATE OR REPLACE FUNCTION protect_equity_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='UPDATE' AND NEW.id=OLD.id AND NEW.owner=OLD.owner THEN
    IF NEW.body->>'visibility'='private' AND NOT (NEW.body ? 'memberId')
       AND NEW.body-ARRAY['visibility','memberId','version']=OLD.body-ARRAY['visibility','memberId','version'] THEN
      RETURN NEW;
    END IF;
    IF OLD.body->>'subtype'='brokerage' AND current_setting('lifeos.equity',true)=OLD.id
       AND NEW.body-ARRAY['quantity','cost','lastDate','version']=OLD.body-ARRAY['quantity','cost','lastDate','version'] THEN
      RETURN NEW;
    END IF;
  END IF;
  RAISE EXCEPTION 'Equity movements are immutable' USING ERRCODE='PJT01';
END $$;
CREATE OR REPLACE TRIGGER equity_entry_guard BEFORE UPDATE OR DELETE ON entries
  FOR EACH ROW WHEN (left(OLD.id,7)='equity_') EXECUTE FUNCTION protect_equity_entry();

CREATE OR REPLACE FUNCTION prevent_open_equity_archive() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS(SELECT FROM entries e WHERE e.owner=OLD.owner AND e.body->>'accountId'=OLD.id
      AND e.body->>'subtype'='brokerage' AND (e.body->>'quantity')::numeric>0) THEN
    RAISE EXCEPTION 'This account has open positions' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER active_equity_account BEFORE UPDATE OF body ON entries
  FOR EACH ROW WHEN (OLD.body->>'kind'='account' AND NEW.body->>'archived'='true')
  EXECUTE FUNCTION prevent_open_equity_archive();
