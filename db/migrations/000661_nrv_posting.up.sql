-- Write-down of inventories to net realisable value, slice 2: posting and
-- reversal (V373, ADR-0082 As built V373; 03-data-model §3.35). A computed
-- run is posted on its key date, debiting each valuation class's write-down
-- account (an expense) and crediting its write-down allowance account (an
-- asset, the inventory's contra account), and the company's previous
-- posted run is reversed in the same transaction: one posted run per
-- company at a time. The material's price and stock value are untouched
-- (the product owner's decision of 2026-12-21).
--
-- Expand only (06 §6.4): the account determination key check widened NOT
-- VALID (000662 validates it; no row breaks it, since no company names the
-- new keys yet), keeping every key 000632 left it (the lease modification's
-- gain and loss among them: batch 145's integration composed the two); the run gains nullable columns and a version the previous
-- version neither reads nor writes, its status and line count checks widened, and an
-- insert-only trigger replaced by one that allows the two transitions
-- alone, which the previous version never makes.
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment', 'lease_modification_gain', 'lease_modification_loss')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold|write_down|write_down_allowance):[0-9A-Z]{1,4}$') NOT VALID;

-- A run is computed, then posted, then reversed by the company's next
-- posted run; its journal entry (none when nothing is written down) and
-- its reversal's are named by id, fiscal year and document number.
ALTER TABLE inventory.nrv_run DROP CONSTRAINT nrv_run_status_check;
-- A company with no stock as at the key date gets a run of no lines, whose
-- posting releases the allowance of the run in force (ADR-0082 As built
-- V373 slice 2); widened, so every row the previous version kept holds.
ALTER TABLE inventory.nrv_run DROP CONSTRAINT nrv_run_line_count_check;
ALTER TABLE inventory.nrv_run ADD CONSTRAINT nrv_run_line_count_check CHECK (line_count >= 0);
ALTER TABLE inventory.nrv_run
  ADD CONSTRAINT nrv_run_status_check CHECK (status IN ('computed', 'posted', 'reversed')),
  ADD COLUMN version               integer NOT NULL DEFAULT 1 CONSTRAINT nrv_run_version_check CHECK (version >= 1),
  ADD COLUMN posted_at             timestamptz,
  ADD COLUMN posted_by             uuid,
  ADD COLUMN journal_entry_id      uuid,
  ADD COLUMN journal_entry_year    smallint,
  ADD COLUMN journal_entry_number  text,
  ADD COLUMN reversed_by_run_id    uuid,
  ADD COLUMN reversal_entry_id     uuid,
  ADD COLUMN reversal_entry_year   smallint,
  ADD COLUMN reversal_entry_number text,
  -- Posted (or since reversed) exactly when it names who posted it and when.
  ADD CONSTRAINT nrv_run_posted CHECK ((status = 'computed') = (posted_at IS NULL) AND (posted_at IS NULL) = (posted_by IS NULL)),
  -- A posted run names its entry exactly when it wrote something down.
  ADD CONSTRAINT nrv_run_entry CHECK (num_nulls(journal_entry_id, journal_entry_year, journal_entry_number) IN (0, 3)
    AND (journal_entry_id IS NOT NULL) = (status <> 'computed' AND write_down > 0)),
  -- Reversed exactly when a later run of the company was posted, and its
  -- entry's reversal named exactly when it had one.
  ADD CONSTRAINT nrv_run_reversed CHECK ((status = 'reversed') = (reversed_by_run_id IS NOT NULL)
    AND num_nulls(reversal_entry_id, reversal_entry_year, reversal_entry_number) IN (0, 3)
    AND (reversal_entry_id IS NOT NULL) = (status = 'reversed' AND journal_entry_id IS NOT NULL)),
  ADD CONSTRAINT nrv_run_reversed_by_fkey FOREIGN KEY (tenant_id, reversed_by_run_id) REFERENCES inventory.nrv_run (tenant_id, id);
-- One posted run per company: its allowance is the one in force.
CREATE UNIQUE INDEX nrv_run_posted_once ON inventory.nrv_run (tenant_id, legal_entity_id) WHERE status = 'posted';
CREATE INDEX nrv_run_by_reversed_by ON inventory.nrv_run (tenant_id, reversed_by_run_id) WHERE reversed_by_run_id IS NOT NULL;

-- What it computed never changes; it moves from computed to posted and
-- from posted to reversed alone, one version at a time, and is never
-- deleted.
CREATE FUNCTION inventory.nrv_run_transition() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF (NEW.tenant_id, NEW.id, NEW.legal_entity_id, NEW.key_date, NEW.currency, NEW.carrying_value, NEW.write_down, NEW.line_count,
      NEW.without_value, NEW.written_down, NEW.negative_value, NEW.created_at, NEW.created_by)
     IS DISTINCT FROM (OLD.tenant_id, OLD.id, OLD.legal_entity_id, OLD.key_date, OLD.currency, OLD.carrying_value, OLD.write_down, OLD.line_count,
      OLD.without_value, OLD.written_down, OLD.negative_value, OLD.created_at, OLD.created_by)
     OR NOT ((OLD.status = 'computed' AND NEW.status = 'posted') OR (OLD.status = 'posted' AND NEW.status = 'reversed'))
     OR NEW.version <> OLD.version + 1
     OR (OLD.status = 'posted' AND (NEW.posted_at, NEW.posted_by, NEW.journal_entry_id, NEW.journal_entry_year, NEW.journal_entry_number)
         IS DISTINCT FROM (OLD.posted_at, OLD.posted_by, OLD.journal_entry_id, OLD.journal_entry_year, OLD.journal_entry_number)) THEN
    RAISE EXCEPTION 'write-down run % moves from computed to posted and from posted to reversed alone, one version at a time, what it computed unchanged', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'nrv_run_transition';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION inventory.nrv_run_transition() OWNER TO erp_owner;
DROP TRIGGER nrv_run_insert_only ON inventory.nrv_run;
CREATE TRIGGER nrv_run_transition BEFORE UPDATE ON inventory.nrv_run FOR EACH ROW EXECUTE FUNCTION inventory.nrv_run_transition();
CREATE TRIGGER nrv_run_no_delete BEFORE DELETE ON inventory.nrv_run FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
REVOKE UPDATE ON inventory.nrv_run FROM erp_app;
GRANT UPDATE (status, version, posted_at, posted_by, journal_entry_id, journal_entry_year, journal_entry_number, reversed_by_run_id,
  reversal_entry_id, reversal_entry_year, reversal_entry_number) ON inventory.nrv_run TO erp_app;

-- Posting a run changes the books: the permission says so.
UPDATE ref.permission SET description = 'Value materials in plants, change their valuation class and change their prices, which revalues their '
  || 'stock; enter net realisable values, compute write-down runs and post them, which reverses the company''s previous one (V373)'
  WHERE code = 'inventory.valuation.write';
