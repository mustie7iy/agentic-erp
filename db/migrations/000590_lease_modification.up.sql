-- Lease modifications and reassessments and the schedule remeasured from
-- them (V093, V105; ADR-0073 §12; IFRS 16.39-46; 03-data-model §3.33). An
-- active contract's change of rent or term, agreed with the lessor (a
-- lease modification, IFRS 16 Appendix A) or a reassessment (IFRS 16.39-43),
-- remeasures its lease liability from the first payment interval the change
-- applies to: the contract's schedule gets a new version, which repeats the
-- earlier lines as they were and computes the rest from the revised
-- payments, and its payments a new revision. Lines a run posted are never
-- changed: the change applies from an interval no run posted. The
-- adjustment of the liability and the right-of-use asset, and any gain or
-- loss, is posted once and kept on the modification.
--
-- Expand only (06 §6.4): columns with a default of 1, the version every
-- existing schedule, line and posting is; the lines' key and the postings'
-- foreign keys widened by it; a new table, a permission, two more account
-- determination keys (the check added NOT VALID, 000591 validates it) and
-- rules that hold the new columns, which the previous version neither reads
-- nor writes.

ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment', 'lease_modification_gain', 'lease_modification_loss')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold):[0-9A-Z]{1,4}$') NOT VALID;

-- The version of its schedule a contract reads: 1 at activation, one more
-- with each modification or reassessment.
ALTER TABLE leases.contract
  ADD COLUMN schedule_version integer NOT NULL DEFAULT 1 CONSTRAINT contract_schedule_version_check CHECK (schedule_version >= 1);

-- Each schedule line belongs to a version of its contract's schedule, and
-- each run posting names the version whose lines it posted.
ALTER TABLE leases.schedule_line
  ADD COLUMN schedule_version integer NOT NULL DEFAULT 1 CONSTRAINT schedule_line_version_check CHECK (schedule_version >= 1);
ALTER TABLE leases.run_posting ADD COLUMN schedule_version integer NOT NULL DEFAULT 1;
ALTER TABLE leases.run_posting DROP CONSTRAINT run_posting_first_line_fkey, DROP CONSTRAINT run_posting_last_line_fkey;
ALTER TABLE leases.schedule_line DROP CONSTRAINT schedule_line_pkey,
  ADD CONSTRAINT schedule_line_pkey PRIMARY KEY (tenant_id, contract_id, schedule_version, line_no);
ALTER TABLE leases.run_posting
  ADD CONSTRAINT run_posting_first_line_fkey FOREIGN KEY (tenant_id, contract_id, schedule_version, first_line_no)
    REFERENCES leases.schedule_line (tenant_id, contract_id, schedule_version, line_no),
  ADD CONSTRAINT run_posting_last_line_fkey FOREIGN KEY (tenant_id, contract_id, schedule_version, last_line_no)
    REFERENCES leases.schedule_line (tenant_id, contract_id, schedule_version, line_no);

-- A modification or reassessment of an active contract (ADR-0073 §12): the
-- schedule version it made and the contract's version after it; the date
-- both parties agreed it (or the reassessment was made), effective_date,
-- the day its entry is posted; the changes apply from line first_line_no,
-- whose interval starts on changes_from, no earlier; the term, payment from that line on and annual rate
-- before and after; the liability at the start of that interval (the
-- schedule's opening liability of the line, a payment due that day in it)
-- and the right-of-use asset's carrying amount then, before and after, and
-- what was recognized in profit or loss (a gain positive). The entry posted
-- the changes, with id as its source document; a modification that moved
-- neither has none. Amounts are in
-- minor units of the contract's currency. Insert-only.
CREATE TABLE leases.modification (
  tenant_id             uuid NOT NULL,
  contract_id           uuid NOT NULL,
  id                    uuid NOT NULL,
  schedule_version      integer NOT NULL CONSTRAINT modification_version_check CHECK (schedule_version >= 2),
  contract_version      integer NOT NULL CONSTRAINT modification_contract_version_check CHECK (contract_version >= 2),
  kind                  text NOT NULL CONSTRAINT modification_kind_check CHECK (kind IN ('modification', 'reassessment')),
  effective_date        date NOT NULL,
  changes_from          date NOT NULL,
  first_line_no         integer NOT NULL CONSTRAINT modification_first_line_check CHECK (first_line_no BETWEEN 2 AND 600),
  term_months_before    integer NOT NULL CONSTRAINT modification_term_before_check CHECK (term_months_before BETWEEN 1 AND 600),
  term_months_after     integer NOT NULL CONSTRAINT modification_term_after_check CHECK (term_months_after BETWEEN 1 AND 600),
  payment_before        bigint NOT NULL CONSTRAINT modification_payment_before_check CHECK (payment_before > 0),
  payment_after         bigint NOT NULL CONSTRAINT modification_payment_after_check CHECK (payment_after > 0),
  rate_before           numeric(9, 6) NOT NULL CONSTRAINT modification_rate_before_check CHECK (rate_before > 0 AND rate_before <= 100),
  rate_after            numeric(9, 6) NOT NULL CONSTRAINT modification_rate_after_check CHECK (rate_after > 0 AND rate_after <= 100),
  liability_before      bigint NOT NULL CONSTRAINT modification_liability_before_check CHECK (liability_before >= 0),
  liability_after       bigint NOT NULL CONSTRAINT modification_liability_after_check CHECK (liability_after >= 0),
  right_of_use_before   bigint NOT NULL CONSTRAINT modification_right_of_use_before_check CHECK (right_of_use_before >= 0),
  right_of_use_after    bigint NOT NULL CONSTRAINT modification_right_of_use_after_check CHECK (right_of_use_after >= 0),
  profit_or_loss        bigint NOT NULL,
  reason                text NOT NULL CONSTRAINT modification_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 500),
  journal_entry_id      uuid,             -- ledger context
  journal_entry_year    smallint,
  journal_entry_number  text CONSTRAINT modification_journal_entry_number_check CHECK (length(journal_entry_number) BETWEEN 1 AND 40),
  created_at            timestamptz NOT NULL DEFAULT now(),
  created_by            uuid NOT NULL,
  PRIMARY KEY (tenant_id, contract_id, schedule_version),
  CONSTRAINT modification_id_once UNIQUE (tenant_id, id),
  CONSTRAINT modification_contract_fkey FOREIGN KEY (tenant_id, contract_id) REFERENCES leases.contract (tenant_id, id),
  -- A modification changes the rent or the term.
  CONSTRAINT modification_changes_check CHECK (term_months_after <> term_months_before OR payment_after <> payment_before),
  -- The changes apply from the agreement on, never before it.
  CONSTRAINT modification_dates_check CHECK (effective_date <= changes_from),
  -- The entry balances: the right-of-use asset's change is the liability's
  -- and the gain (a loss negative).
  CONSTRAINT modification_balance_check CHECK (right_of_use_after - right_of_use_before = liability_after - liability_before + profit_or_loss),
  -- An entry exactly when something moved.
  CONSTRAINT modification_entry_check CHECK ((journal_entry_id IS NULL) = (journal_entry_year IS NULL)
    AND (journal_entry_id IS NULL) = (journal_entry_number IS NULL)
    AND (journal_entry_id IS NULL) = (liability_after = liability_before AND right_of_use_after = right_of_use_before))
);
SELECT platform.secure_table('leases.modification'::regclass);
REVOKE UPDATE, DELETE ON leases.modification FROM erp_app;

-- A schedule line and a modification are written for the version of the
-- schedule the contract reads: a modification moves the contract to its
-- version first, and a superseded version is history.
CREATE FUNCTION leases.check_current_schedule_version() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  current integer;
BEGIN
  SELECT schedule_version INTO current FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
  IF FOUND AND current <> NEW.schedule_version THEN
    RAISE EXCEPTION 'lease contract %: % of schedule version % written while it reads version % (lease_schedule_of_current_version)',
        NEW.contract_id, TG_TABLE_NAME, NEW.schedule_version, current
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_schedule_of_current_version';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION leases.check_current_schedule_version() OWNER TO erp_owner;
CREATE TRIGGER lease_schedule_of_current_version BEFORE INSERT ON leases.schedule_line
  FOR EACH ROW EXECUTE FUNCTION leases.check_current_schedule_version();
CREATE TRIGGER lease_schedule_of_current_version BEFORE INSERT ON leases.modification
  FOR EACH ROW EXECUTE FUNCTION leases.check_current_schedule_version();

-- A run posts the lines of the version the contract reads (and, as
-- before, a line once): a run that read a version a modification has
-- since superseded posts nothing of it.
CREATE OR REPLACE FUNCTION leases.check_run_posting() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  k record;
BEGIN
  SELECT legal_entity_id INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
  IF FOUND THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('leases.run:' || NEW.tenant_id::text || ':' || k.legal_entity_id::text, 0));
    -- Read after the lock: a modification moves the version under it.
    SELECT schedule_version INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
    IF k.schedule_version <> NEW.schedule_version THEN
      RAISE EXCEPTION 'lease run posting of contract %: lines of schedule version % while it reads version % (lease_schedule_of_current_version)',
          NEW.contract_id, NEW.schedule_version, k.schedule_version
        USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_schedule_of_current_version';
    END IF;
  END IF;
  IF EXISTS (SELECT FROM leases.run_posting p WHERE p.tenant_id = NEW.tenant_id AND p.contract_id = NEW.contract_id
      AND p.last_line_no >= NEW.first_line_no) THEN
    RAISE EXCEPTION 'lease run posting of contract % from line %: a line is posted once (lease_line_posted_once)', NEW.contract_id, NEW.first_line_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_line_posted_once';
  END IF;
  RETURN NEW;
END $$;

-- Payments are written for a draft's current revision, as before, and for
-- an active contract's current revision once a modification has moved it
-- to a new schedule version whose lines are not written yet: the revised
-- payments come before the lines measured from them.
CREATE OR REPLACE FUNCTION leases.check_payment_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  k record;
BEGIN
  SELECT status, payments_revision, schedule_version INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
  IF FOUND AND (k.payments_revision <> NEW.revision OR (k.status <> 'draft' AND (k.schedule_version = 1
      OR EXISTS (SELECT FROM leases.schedule_line l WHERE l.tenant_id = NEW.tenant_id AND l.contract_id = NEW.contract_id
        AND l.schedule_version = k.schedule_version)))) THEN
    RAISE EXCEPTION 'lease contract %: payments are written for a draft''s current revision, or a remeasured schedule''s before its lines (lease_payment_of_current_draft)',
        NEW.contract_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_payment_of_current_draft';
  END IF;
  RETURN NEW;
END $$;

-- An active contract changes its lessor and cost center (V092), and its
-- term, payment, rate and payments' revision only as a modification moves
-- it to the next schedule version and payments' revision together. A
-- draft's schedule version stays 1: a draft has no stored schedule.
CREATE OR REPLACE FUNCTION leases.check_contract_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  movable CONSTANT text[] := ARRAY['lessor_id', 'cost_center_id', 'version', 'updated_by', 'updated_at'];
  remeasured CONSTANT text[] := movable || ARRAY['term_months', 'payment_amount', 'annual_rate', 'payments_revision', 'schedule_version'];
  allowed text[] := movable;
BEGIN
  IF OLD.status = 'draft' THEN
    IF NEW.schedule_version <> OLD.schedule_version THEN
      RAISE EXCEPTION 'lease contract %: a draft has no stored schedule to version (lease_contract_fixed_once_active)', OLD.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_contract_fixed_once_active';
    END IF;
    RETURN NEW;
  END IF;
  IF NEW.schedule_version = OLD.schedule_version + 1 AND NEW.payments_revision = OLD.payments_revision + 1 THEN
    allowed := remeasured;
  END IF;
  IF to_jsonb(NEW) - allowed IS DISTINCT FROM to_jsonb(OLD) - allowed THEN
    RAISE EXCEPTION 'lease contract %: only a draft changes, an active one its lessor and cost center, and its terms as a modification remeasures it (lease_contract_fixed_once_active)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_contract_fixed_once_active';
  END IF;
  RETURN NEW;
END $$;

GRANT UPDATE (schedule_version) ON leases.contract TO erp_app;

-- Modifying or reassessing lease contracts (ADR-0073 §6, §12).
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('leases.contract.modify', 'Modify or reassess active lease contracts, which remeasures the lease liability and posts the adjustment', false);
