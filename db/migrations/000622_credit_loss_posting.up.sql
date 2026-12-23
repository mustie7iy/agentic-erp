-- V020 slice 2 (ADR-0063 As built V020): a computed credit loss run is
-- posted, the change of the allowance from the company's run in force
-- before it, and reversed. Expand only: a wider status check, two new
-- tables and a trigger; the previous version writes only computed runs,
-- which the new rules accept.

-- A run's status: computed (nothing posted), posted (the company's run in
-- force: its allowance is what the ledger holds), superseded (posted, and
-- a later run posted against it), reversed (its entry reversed). At most
-- one run of a company is in force.
ALTER TABLE receivables.credit_loss_run DROP CONSTRAINT credit_loss_run_status_check;
ALTER TABLE receivables.credit_loss_run ADD CONSTRAINT credit_loss_run_status_check
  CHECK (status IN ('computed', 'posted', 'superseded', 'reversed'));
CREATE UNIQUE INDEX credit_loss_run_in_force ON receivables.credit_loss_run (tenant_id, legal_entity_id) WHERE status = 'posted';

-- A run's posting: the run it was posted against (the company's run in
-- force then, none for the first), that run's allowance, the run's own
-- and the change between them, posted on the run's key date. A change of
-- zero posts no entry; any other names the entry (ledger context). Kept
-- as written.
CREATE TABLE receivables.credit_loss_posting (
  tenant_id            uuid NOT NULL,
  run_id               uuid NOT NULL,
  legal_entity_id      uuid NOT NULL,
  posting_date         date NOT NULL,
  previous_run_id      uuid,
  previous_allowance   bigint NOT NULL CONSTRAINT credit_loss_posting_previous_check CHECK (previous_allowance >= 0),
  allowance            bigint NOT NULL CONSTRAINT credit_loss_posting_allowance_check CHECK (allowance >= 0),
  change               bigint NOT NULL,
  journal_entry_id     uuid,   -- ledger context
  journal_entry_year   smallint,
  document_number      text,
  posted_at            timestamptz NOT NULL DEFAULT now(),
  posted_by            uuid NOT NULL,
  PRIMARY KEY (tenant_id, run_id),
  CONSTRAINT credit_loss_posting_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES receivables.credit_loss_run (tenant_id, id),
  CONSTRAINT credit_loss_posting_previous_fkey FOREIGN KEY (tenant_id, previous_run_id) REFERENCES receivables.credit_loss_run (tenant_id, id),
  CONSTRAINT credit_loss_posting_amounts CHECK (change = allowance - previous_allowance AND run_id IS DISTINCT FROM previous_run_id
    AND (previous_run_id IS NOT NULL OR previous_allowance = 0)),
  CONSTRAINT credit_loss_posting_entry CHECK (
    (change = 0 AND journal_entry_id IS NULL AND journal_entry_year IS NULL AND document_number IS NULL)
    OR (change <> 0 AND journal_entry_id IS NOT NULL AND journal_entry_year IS NOT NULL AND document_number IS NOT NULL))
);
CREATE TRIGGER credit_loss_posting_immutable BEFORE UPDATE OR DELETE ON receivables.credit_loss_posting
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.credit_loss_posting'::regclass);

-- A posting is of a computed run, on its key date, at its allowance, in
-- its company; the run it was posted against is that company's run in
-- force, of a key date not later, at the allowance written.
CREATE FUNCTION receivables.check_credit_loss_posting() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  r receivables.credit_loss_run;
  prev receivables.credit_loss_run;
BEGIN
  SELECT * INTO r FROM receivables.credit_loss_run WHERE tenant_id = NEW.tenant_id AND id = NEW.run_id;
  IF r.status <> 'computed' OR r.key_date <> NEW.posting_date OR r.allowance <> NEW.allowance OR r.legal_entity_id <> NEW.legal_entity_id THEN
    RAISE EXCEPTION 'credit loss run % is posted once, computed, on its key date at its allowance', NEW.run_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_posting_run';
  END IF;
  IF NEW.previous_run_id IS NOT NULL THEN
    SELECT * INTO prev FROM receivables.credit_loss_run WHERE tenant_id = NEW.tenant_id AND id = NEW.previous_run_id;
    IF prev.status <> 'posted' OR prev.legal_entity_id <> NEW.legal_entity_id OR prev.key_date > r.key_date
       OR prev.allowance <> NEW.previous_allowance THEN
      RAISE EXCEPTION 'credit loss run % is posted against its company''s run in force', NEW.run_id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_posting_previous';
    END IF;
  ELSIF EXISTS (SELECT FROM receivables.credit_loss_run WHERE tenant_id = NEW.tenant_id AND legal_entity_id = NEW.legal_entity_id
                AND status = 'posted') THEN
    RAISE EXCEPTION 'credit loss run % is posted against its company''s run in force', NEW.run_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_posting_previous';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_posting() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_posting_check BEFORE INSERT ON receivables.credit_loss_posting
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_posting();

-- A run's reversal: the entry reversing its posting's (none for a change
-- of zero), why, and who reversed it when. Kept as written.
CREATE TABLE receivables.credit_loss_reversal (
  tenant_id            uuid NOT NULL,
  run_id               uuid NOT NULL,
  journal_entry_id     uuid,   -- ledger context
  journal_entry_year   smallint,
  document_number      text,
  reason               text NOT NULL CONSTRAINT credit_loss_reversal_reason_check CHECK (char_length(reason) BETWEEN 1 AND 200 AND btrim(reason) <> ''),
  reversed_at          timestamptz NOT NULL DEFAULT now(),
  reversed_by          uuid NOT NULL,
  PRIMARY KEY (tenant_id, run_id),
  CONSTRAINT credit_loss_reversal_posting_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES receivables.credit_loss_posting (tenant_id, run_id),
  CONSTRAINT credit_loss_reversal_entry CHECK ((journal_entry_id IS NULL) = (journal_entry_year IS NULL)
    AND (journal_entry_id IS NULL) = (document_number IS NULL))
);
CREATE TRIGGER credit_loss_reversal_immutable BEFORE UPDATE OR DELETE ON receivables.credit_loss_reversal
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.credit_loss_reversal'::regclass);

-- A reversal reverses the run in force, and an entry exactly when its
-- posting posted one.
CREATE FUNCTION receivables.check_credit_loss_reversal() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM receivables.credit_loss_run r JOIN receivables.credit_loss_posting p ON p.tenant_id = r.tenant_id AND p.run_id = r.id
                 WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.run_id AND r.status = 'posted'
                   AND (p.journal_entry_id IS NULL) = (NEW.journal_entry_id IS NULL)) THEN
    RAISE EXCEPTION 'credit loss run % is reversed while in force, its entry with it', NEW.run_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_reversal_run';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_reversal() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_reversal_check BEFORE INSERT ON receivables.credit_loss_reversal
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_reversal();

-- A run's status moves computed → posted (with its posting), posted →
-- superseded (a later run posted against it), superseded → posted (that
-- run reversed), posted → reversed (with its reversal); no other way.
CREATE FUNCTION receivables.check_credit_loss_run_status() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  ok boolean;
BEGIN
  IF NEW.status = OLD.status THEN
    RETURN NEW;
  END IF;
  ok := CASE OLD.status || '>' || NEW.status
    -- posted with its posting
    WHEN 'computed>posted' THEN EXISTS (SELECT FROM receivables.credit_loss_posting WHERE tenant_id = NEW.tenant_id AND run_id = NEW.id)
    -- a run being posted against it
    WHEN 'posted>superseded' THEN EXISTS (SELECT FROM receivables.credit_loss_posting p JOIN receivables.credit_loss_run r
        ON r.tenant_id = p.tenant_id AND r.id = p.run_id WHERE p.tenant_id = NEW.tenant_id AND p.previous_run_id = NEW.id AND r.status = 'computed')
    -- no run posted against it left in force or superseded: the last reversed
    WHEN 'superseded>posted' THEN NOT EXISTS (SELECT FROM receivables.credit_loss_posting p JOIN receivables.credit_loss_run r
        ON r.tenant_id = p.tenant_id AND r.id = p.run_id WHERE p.tenant_id = NEW.tenant_id AND p.previous_run_id = NEW.id
        AND r.status IN ('posted', 'superseded'))
    -- reversed with its reversal
    WHEN 'posted>reversed' THEN EXISTS (SELECT FROM receivables.credit_loss_reversal WHERE tenant_id = NEW.tenant_id AND run_id = NEW.id)
    ELSE false
  END;
  IF NOT ok THEN
    RAISE EXCEPTION 'credit loss run %: % does not move to %', NEW.id, OLD.status, NEW.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_run_status_moves';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_run_status() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_run_status BEFORE UPDATE OF status ON receivables.credit_loss_run
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_status();

-- The other way round: a posting written leaves its run posted (or later
-- superseded or reversed), a reversal written leaves it reversed, checked
-- when the transaction that writes it commits.
CREATE FUNCTION receivables.check_credit_loss_run_moved() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  status text;
BEGIN
  SELECT r.status INTO status FROM receivables.credit_loss_run r WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.run_id;
  IF status = 'computed' OR (TG_TABLE_NAME = 'credit_loss_reversal' AND status <> 'reversed') THEN
    RAISE EXCEPTION 'credit loss run % moves with its %', NEW.run_id, TG_TABLE_NAME
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_run_moved';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION receivables.check_credit_loss_run_moved() OWNER TO erp_owner;
CREATE CONSTRAINT TRIGGER credit_loss_posting_moved AFTER INSERT ON receivables.credit_loss_posting
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_moved();
CREATE CONSTRAINT TRIGGER credit_loss_reversal_moved AFTER INSERT ON receivables.credit_loss_reversal
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_moved();

-- Posting and reversing runs is the same duty as computing them: the
-- permission's description says so.
UPDATE ref.permission SET description = 'Set the provision matrix for expected credit losses, compute allowance runs and post and reverse them'
  WHERE code = 'receivables.credit_loss.write';
