-- Append-only audit trail. Existing accounts, activity and totals remain
-- authoritative for legacy records. Only new journal writes create these rows.
CREATE TABLE IF NOT EXISTS finance_journal (
  id text PRIMARY KEY,
  owner text NOT NULL REFERENCES members(id),
  posted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  body jsonb NOT NULL,
  account_id text GENERATED ALWAYS AS (body->>'accountId') STORED NOT NULL REFERENCES entries(id),
  to_id text GENERATED ALWAYS AS (body->>'toId') STORED REFERENCES entries(id),
  reversal_of text UNIQUE REFERENCES finance_journal(id),
  key_hash text NOT NULL,
  fingerprint text NOT NULL,
  UNIQUE(owner,key_hash),
  CHECK (reversal_of IS DISTINCT FROM id),
  CONSTRAINT finance_journal_positive_amount CHECK ((body->>'amount')::numeric > 0),
  CHECK ((body->>'kind' = 'transfer') = (to_id IS NOT NULL)),
  CHECK (to_id IS DISTINCT FROM account_id)
);
CREATE INDEX IF NOT EXISTS finance_journal_order ON finance_journal (posted_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS finance_journal_source ON finance_journal (account_id);
CREATE INDEX IF NOT EXISTS finance_journal_dest ON finance_journal (to_id) WHERE to_id IS NOT NULL;

-- Debit is positive. FX exchanges use a clearing leg in *each* currency.
-- A fractional conversion rate is never used to regenerate a posted amount.
CREATE TABLE IF NOT EXISTS finance_posting (
  journal_id text NOT NULL REFERENCES finance_journal(id),
  ordinal smallint NOT NULL,
  bucket text NOT NULL,
  account_id text REFERENCES entries(id),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount numeric NOT NULL CHECK (amount <> 0 AND abs(amount) < 1000000000000000),
  PRIMARY KEY (journal_id,ordinal),
  CHECK ((bucket = 'account') = (account_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS finance_posting_account ON finance_posting(account_id) WHERE account_id IS NOT NULL;

-- Expand the original kind and posting bounds once, including on populated
-- installations. Keep the original amount, account and transfer checks.
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='finance_journal'::regclass AND conname='finance_journal_kind_v2') THEN
    -- The original unnamed single-column checks on body are numbered in
    -- declaration order. Only drop the constraint restricting kinds.
    IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='finance_journal'::regclass
               AND conname='finance_journal_body_check' AND pg_get_constraintdef(oid) LIKE '%refund%') THEN
      ALTER TABLE finance_journal DROP CONSTRAINT finance_journal_body_check;
    END IF;
    ALTER TABLE finance_journal ADD CONSTRAINT finance_journal_kind_v2 CHECK (
      body ? 'kind' AND body->>'kind' IN ('income','expense','fee','refund','transfer','adjustment')
      AND CASE WHEN body->>'kind'='adjustment'
         THEN body ? 'direction' AND body->>'direction' IN ('increase','decrease')
         ELSE NOT (body ? 'direction') END
      AND (NOT (body ? 'splits') OR (
        body->>'kind' IN ('income','expense') AND jsonb_array_length(body->'splits') BETWEEN 2 AND 20
      ))
    );
    ALTER TABLE finance_posting
      DROP CONSTRAINT IF EXISTS finance_posting_ordinal_check,
      DROP CONSTRAINT IF EXISTS finance_posting_bucket_check,
      ADD CONSTRAINT finance_posting_ordinal_v2 CHECK (ordinal BETWEEN 1 AND 21),
      ADD CONSTRAINT finance_posting_bucket_v2 CHECK (bucket IN ('account','income','expense','fee','exchange','adjustment'));
  END IF;
END $$;

CREATE OR REPLACE FUNCTION finance_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'Posted transactions are immutable' USING ERRCODE='PJT01';
END $$;
CREATE OR REPLACE TRIGGER journal_immutable BEFORE UPDATE OR DELETE ON finance_journal
  FOR EACH ROW EXECUTE FUNCTION finance_immutable();
CREATE OR REPLACE TRIGGER posting_immutable BEFORE UPDATE OR DELETE ON finance_posting
  FOR EACH ROW EXECUTE FUNCTION finance_immutable();

-- The posting set must be complete at commit, including transactions with
-- no legs. Rechecking the expected count also prevents appending extra legs
-- to an already completed transaction.
CREATE OR REPLACE FUNCTION finance_check_balance() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  txid text;
  expected integer;
BEGIN
  IF TG_TABLE_NAME='finance_journal' THEN
    txid := NEW.id;
  ELSE
    txid := NEW.journal_id;
  END IF;
  SELECT 1 + coalesce(jsonb_array_length(body->'splits'),1)
           + CASE WHEN to_id IS NOT NULL AND body->>'currency' <> body->>'toCurrency' THEN 2 ELSE 0 END
           + CASE WHEN (body->>'fee')::numeric > 0 THEN 2 ELSE 0 END INTO expected
    FROM finance_journal WHERE id=txid;
  IF (SELECT count(*) <> expected OR max(ordinal) <> expected FROM finance_posting WHERE journal_id=txid) OR
     EXISTS (SELECT FROM finance_posting WHERE journal_id=txid GROUP BY currency HAVING sum(amount) <> 0) THEN
    RAISE EXCEPTION 'Incomplete or unbalanced transaction' USING ERRCODE='23514';
  END IF;
  RETURN NULL;
END $$;
DROP TRIGGER IF EXISTS journal_balanced ON finance_journal;
CREATE CONSTRAINT TRIGGER journal_balanced AFTER INSERT ON finance_journal
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION finance_check_balance();
DROP TRIGGER IF EXISTS posting_balanced ON finance_posting;
CREATE CONSTRAINT TRIGGER posting_balanced AFTER INSERT ON finance_posting
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION finance_check_balance();

-- Older API routes can tighten visibility when an account is made private.
-- No edits to economic data are allowed. Only a linked reversal retires a
-- compatibility projection. The journal, including its original inputs, stays.
CREATE OR REPLACE FUNCTION finance_guard_entry() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  fields text[] := ARRAY['visibility','memberId','version'];
BEGIN
  IF left(OLD.id,8)='journal_' THEN
    IF TG_OP='DELETE' AND EXISTS (
        SELECT FROM finance_journal WHERE reversal_of=split_part(substr(OLD.id,9),'.',1)
      ) THEN RETURN OLD; END IF;
    IF TG_OP='UPDATE' AND NEW.id=OLD.id AND NEW.owner=OLD.owner AND
       NEW.body->>'visibility'='private' AND OLD.body->>'visibility'<>'private' AND
       NOT (NEW.body ? 'memberId') AND NEW.body-fields=OLD.body-fields THEN
      RETURN NEW;
    END IF;
    RAISE EXCEPTION 'Posted entry is immutable' USING ERRCODE='PJT01';
  END IF;
  IF OLD.body->>'kind'='account' AND
     (TG_OP='DELETE' OR NEW.body->>'currency' IS DISTINCT FROM OLD.body->>'currency') AND
     EXISTS (SELECT FROM finance_journal WHERE account_id=OLD.id OR to_id=OLD.id) THEN
    RAISE EXCEPTION 'Account has posting history' USING ERRCODE='PJT01';
  END IF;
  IF TG_OP='DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER finance_guard_entry BEFORE UPDATE OR DELETE ON entries
  FOR EACH ROW EXECUTE FUNCTION finance_guard_entry();
