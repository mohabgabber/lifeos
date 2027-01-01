-- Terms belong to funded instruments only. Existing certificate entries
-- have no row here, so no funding or historical cash flows are inferred.
CREATE TABLE IF NOT EXISTS finance_certificate (
  id text PRIMARY KEY REFERENCES entries(id),
  owner text NOT NULL REFERENCES members(id),
  terms jsonb NOT NULL,
  cycle_start date NOT NULL,
  status text NOT NULL CHECK(status IN ('active','matured','redeemed'))
);
CREATE INDEX IF NOT EXISTS active_certificates ON finance_certificate(owner,id) WHERE status='active';

-- Every event balances the principal asset, the cash account, interest
-- income and any penalty. The unique key is the intended schedule occurrence.
CREATE TABLE IF NOT EXISTS finance_certificate_event (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  certificate_id text NOT NULL REFERENCES finance_certificate(id),
  day date NOT NULL,
  kind text NOT NULL CHECK(kind IN ('funding','coupon','reinvestment','renewal','maturity','redemption')),
  principal numeric NOT NULL CHECK(principal>=0),
  principal_delta numeric NOT NULL,
  cash_amount numeric NOT NULL,
  expected_interest numeric NOT NULL CHECK(expected_interest>=0),
  interest numeric NOT NULL CHECK(interest>=0),
  penalty numeric NOT NULL CHECK(penalty>=0),
  recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
  CHECK(cash_amount + principal_delta + penalty = interest),
  CHECK((kind='funding') = (cash_amount<0)),
  CHECK((kind IN ('redemption','maturity')) = (principal=0)),
  UNIQUE(certificate_id,day,kind)
);
CREATE UNIQUE INDEX IF NOT EXISTS certificate_funded_once ON finance_certificate_event(certificate_id) WHERE kind='funding';
CREATE UNIQUE INDEX IF NOT EXISTS certificate_closed_once ON finance_certificate_event(certificate_id) WHERE kind IN ('redemption','maturity');
CREATE UNIQUE INDEX IF NOT EXISTS certificate_coupon_once ON finance_certificate_event(certificate_id,day) WHERE kind IN ('coupon','reinvestment','renewal','maturity');
CREATE OR REPLACE TRIGGER immutable_certificate_flows BEFORE UPDATE OR DELETE ON finance_certificate_event
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();

CREATE TABLE IF NOT EXISTS finance_certificate_key (
  owner text REFERENCES members(id),
  key_hash text NOT NULL,
  fingerprint text NOT NULL,
  certificate_id text NOT NULL REFERENCES finance_certificate(id),
  PRIMARY KEY (owner,key_hash)
);

-- NULL before the opening day, zero after closing. Never substitute the
-- current principal for an earlier day's balance.
CREATE OR REPLACE FUNCTION finance_certificate_principal(certificate_id text,as_of_day text)
RETURNS numeric LANGUAGE sql STABLE AS $$
  SELECT sum(principal_delta) FROM finance_certificate_event e
    WHERE e.certificate_id=$1 AND e.day<=$2::date
$$;

-- Old clients may narrow grants or pause a disabled member's certificate.
-- Movement amounts never change. Only the certificate service can update
-- the funded position after recording a coupon, renewal or redemption.
CREATE OR REPLACE FUNCTION protect_funded_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='DELETE' THEN
    RAISE EXCEPTION 'Funded history is retained' USING ERRCODE='PJT01';
  END IF;
  IF NEW.id=OLD.id AND NEW.owner=OLD.owner THEN
    IF NEW.body->>'visibility'='private' AND NOT (NEW.body ? 'memberId')
       AND NEW.body-ARRAY['visibility','memberId','version']=OLD.body-ARRAY['visibility','memberId','version'] THEN
      RETURN NEW;
    END IF;
    IF OLD.body->>'kind'='certificate' AND
       (current_setting('lifeos.certificate',true)=OLD.id OR
        (NEW.body->>'paused'='true' AND NEW.body-ARRAY['paused','version']=OLD.body-ARRAY['paused','version'])) THEN
      RETURN NEW;
    END IF;
  END IF;
  RAISE EXCEPTION 'Funded movements are immutable' USING ERRCODE='PJT01';
END $$;
CREATE OR REPLACE TRIGGER funded_entry_guard BEFORE UPDATE OR DELETE ON entries
  FOR EACH ROW WHEN (left(OLD.id,7)='funded_') EXECUTE FUNCTION protect_funded_entry();
