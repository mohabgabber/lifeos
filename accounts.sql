-- Earliest movement touching each side of an account, including versions
-- which have been reversed or deleted. No scan of the full archive on reads.
CREATE INDEX IF NOT EXISTS finance_source_dates
  ON finance_entry_versions ((body->>'accountId'),(body->>'date'))
  WHERE body->>'kind' IN ('expense','income','transfer');
CREATE INDEX IF NOT EXISTS finance_destination_dates
  ON finance_entry_versions ((body->>'toId'),(body->>'date'))
  WHERE body->>'kind'='transfer';

CREATE OR REPLACE FUNCTION finance_first_movement(account text)
RETURNS text LANGUAGE sql STABLE AS $$
  SELECT least(
    (SELECT body->>'date' FROM finance_entry_versions
       WHERE body->>'kind' IN ('expense','income','transfer') AND body->>'accountId'=account
       ORDER BY body->>'date' LIMIT 1),
    (SELECT body->>'date' FROM finance_entry_versions
       WHERE body->>'kind'='transfer' AND body->>'toId'=account
       ORDER BY body->>'date' LIMIT 1)
  );
$$;

-- Enforce the historical floor even for a compatibility client or a rolled
-- back application. The account's current grants may still be narrowed.
CREATE OR REPLACE FUNCTION finance_protect_history() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE first_day text;
BEGIN
  IF OLD.body->>'kind'='account' THEN
    first_day := finance_first_movement(OLD.id);
    IF first_day IS NOT NULL AND
      (TG_OP='DELETE' OR NEW.body->>'kind' IS DISTINCT FROM 'account'
       OR NEW.body->>'currency' IS DISTINCT FROM OLD.body->>'currency'
       OR (NEW.body->>'amount')::numeric IS DISTINCT FROM (OLD.body->>'amount')::numeric
       OR NEW.body->>'date' > first_day) THEN
        RAISE EXCEPTION 'Preserve historical account terms' USING ERRCODE='PJT01';
    END IF;
  END IF;
  IF TG_OP='DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER protect_account_history BEFORE UPDATE OR DELETE ON entries
  FOR EACH ROW EXECUTE FUNCTION finance_protect_history();
