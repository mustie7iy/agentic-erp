-- Lease payments posted by the lease run (V102; ADR-0073 §13; 03-data-model
-- §3.33). A contract says how its payments reach the lessor's account:
-- `invoice`, as before, a person posts the lessor's invoice against the
-- lease liability; `run`, the company's lease run posts each payment due
-- by its period's last day, the lease liability debited and the lessor's
-- reconciliation account credited with an open item due on the payment's
-- date, which a payment run pays. It is a term of the contract, fixed once
-- it is active (lease_contract_fixed_once_active compares every column but
-- the lessor's, the cost center's and a remeasurement's), and a payment is
-- posted once.
--
-- Expand only (06 §6.4): a column with a default every existing contract
-- takes, two run columns with a default of zero, a new table and its rule,
-- which the previous version neither reads nor writes.

ALTER TABLE leases.contract
  ADD COLUMN payment_posting text NOT NULL DEFAULT 'invoice'
    CONSTRAINT contract_payment_posting_check CHECK (payment_posting IN ('invoice', 'run'));
-- A draft's correction changes it (ADR-0073 §10).
GRANT UPDATE (payment_posting) ON leases.contract TO erp_app;

-- What a run posted of payments: the payment postings it made, one per
-- contract, and their payments added up, in minor units of the run's
-- currency. A payment is more than zero, so a run that posted no payment
-- posted no amount and the other way round.
ALTER TABLE leases.run
  ADD COLUMN payment_count integer NOT NULL DEFAULT 0,
  ADD COLUMN payment_amount bigint NOT NULL DEFAULT 0 CONSTRAINT run_payment_amount_check CHECK (payment_amount >= 0),
  ADD CONSTRAINT run_payment_count_check CHECK (payment_count BETWEEN 0 AND contract_count),
  ADD CONSTRAINT run_payments_posted_check CHECK ((payment_count = 0) = (payment_amount = 0));

-- What a run posted of one contract's payments (ADR-0073 §13): its
-- payments first_payment_no to last_payment_no, the lines of the schedule
-- version the contract read (a payment is numbered as its line), their
-- amount added up, in minor units of the contract's currency, and the
-- entry, dated posting_date: the last payment's due date, or the run's
-- period's first day for payments of earlier periods caught up. id is the
-- entry's source document. lessor_id is the partner whose open item the
-- entry posted, kept because an active contract's lessor may be corrected
-- later (V092). lessor_id and journal_entry_id are other contexts' (02
-- §2.1). Insert-only.
CREATE TABLE leases.payment_posting (
  tenant_id             uuid NOT NULL,
  run_id                uuid NOT NULL,
  contract_id           uuid NOT NULL,
  id                    uuid NOT NULL,
  schedule_version      integer NOT NULL,
  first_payment_no      integer NOT NULL,
  last_payment_no       integer NOT NULL,
  payment_amount        bigint NOT NULL CONSTRAINT payment_posting_amount_check CHECK (payment_amount > 0),
  posting_date          date NOT NULL,
  lessor_id             uuid NOT NULL,    -- partner context
  journal_entry_id      uuid NOT NULL,    -- ledger context
  journal_entry_year    smallint NOT NULL,
  journal_entry_number  text NOT NULL CONSTRAINT payment_posting_journal_entry_number_check CHECK (length(journal_entry_number) BETWEEN 1 AND 40),
  PRIMARY KEY (tenant_id, run_id, contract_id),
  CONSTRAINT payment_posting_id_once UNIQUE (tenant_id, id),
  CONSTRAINT payment_posting_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES leases.run (tenant_id, id),
  CONSTRAINT payment_posting_contract_fkey FOREIGN KEY (tenant_id, contract_id) REFERENCES leases.contract (tenant_id, id),
  -- The payments posted are those of lines of the contract's stored schedule.
  CONSTRAINT payment_posting_first_fkey FOREIGN KEY (tenant_id, contract_id, schedule_version, first_payment_no)
    REFERENCES leases.schedule_line (tenant_id, contract_id, schedule_version, line_no),
  CONSTRAINT payment_posting_last_fkey FOREIGN KEY (tenant_id, contract_id, schedule_version, last_payment_no)
    REFERENCES leases.schedule_line (tenant_id, contract_id, schedule_version, line_no),
  CONSTRAINT payment_posting_payments_check CHECK (first_payment_no <= last_payment_no)
);
-- A contract's payment postings, whose last payment the next run starts
-- after, and which a contract's payments are read with.
CREATE INDEX payment_posting_by_contract ON leases.payment_posting (tenant_id, contract_id, last_payment_no);
SELECT platform.secure_table('leases.payment_posting'::regclass);
REVOKE UPDATE, DELETE ON leases.payment_posting FROM erp_app;

-- A payment is posted once, by the run of a contract whose payments the run
-- posts, from the schedule version the contract reads. The company's runs
-- are held by the advisory lock a run takes first and a modification takes
-- after the contract's row lock (ADR-0073 §12), so the contract's version
-- and postings are read after it.
CREATE FUNCTION leases.check_payment_posting() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  k record;
BEGIN
  SELECT legal_entity_id INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
  IF FOUND THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('leases.run:' || NEW.tenant_id::text || ':' || k.legal_entity_id::text, 0));
    SELECT schedule_version, payment_posting INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
    IF k.payment_posting <> 'run' THEN
      RAISE EXCEPTION 'lease payment posting of contract %: its payments are posted by the lessor''s invoice, not by a run (lease_payment_posted_by_run)',
          NEW.contract_id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_payment_posted_by_run';
    END IF;
    IF k.schedule_version <> NEW.schedule_version THEN
      RAISE EXCEPTION 'lease payment posting of contract %: payments of schedule version % while it reads version % (lease_schedule_of_current_version)',
          NEW.contract_id, NEW.schedule_version, k.schedule_version
        USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_schedule_of_current_version';
    END IF;
  END IF;
  IF EXISTS (SELECT FROM leases.payment_posting p WHERE p.tenant_id = NEW.tenant_id AND p.contract_id = NEW.contract_id
      AND p.last_payment_no >= NEW.first_payment_no) THEN
    RAISE EXCEPTION 'lease payment posting of contract % from payment %: a payment is posted once (lease_payment_posted_once)', NEW.contract_id,
        NEW.first_payment_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_payment_posted_once';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION leases.check_payment_posting() OWNER TO erp_owner;
CREATE TRIGGER lease_payment_posted_once BEFORE INSERT ON leases.payment_posting
  FOR EACH ROW EXECUTE FUNCTION leases.check_payment_posting();
