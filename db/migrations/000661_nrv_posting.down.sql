-- The revert is refused while a run is posted or reversed, a run has no
-- lines or a company names a write-down account: the previous version cannot hold them (06
-- §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.nrv_run WHERE status <> 'computed' OR line_count = 0)
     OR EXISTS (SELECT FROM ledger.account_determination WHERE key ~ '^inventory_write_down(_allowance)?:')
     OR EXISTS (SELECT FROM ledger.account_determination_removal WHERE key ~ '^inventory_write_down(_allowance)?:') THEN
    RAISE EXCEPTION 'write-down runs are posted or have no lines, or a company names a write-down account; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
UPDATE ref.permission SET description = 'Value materials in plants, change their valuation class and change their prices, which revalues their '
  || 'stock; enter net realisable values and compute write-down runs (V373)' WHERE code = 'inventory.valuation.write';
DROP TRIGGER nrv_run_no_delete ON inventory.nrv_run;
DROP TRIGGER nrv_run_transition ON inventory.nrv_run;
DROP FUNCTION inventory.nrv_run_transition();
CREATE TRIGGER nrv_run_insert_only BEFORE UPDATE OR DELETE ON inventory.nrv_run FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
-- The table's grant as 000660 left it (platform.secure_table's): the column
-- grant on status outlives the columns dropped below, so it is revoked.
REVOKE UPDATE (status) ON inventory.nrv_run FROM erp_app;
GRANT UPDATE ON inventory.nrv_run TO erp_app;
DROP INDEX inventory.nrv_run_by_reversed_by;
DROP INDEX inventory.nrv_run_posted_once;
ALTER TABLE inventory.nrv_run
  DROP CONSTRAINT nrv_run_reversed_by_fkey,
  DROP CONSTRAINT nrv_run_reversed,
  DROP CONSTRAINT nrv_run_entry,
  DROP CONSTRAINT nrv_run_posted,
  DROP CONSTRAINT nrv_run_status_check,
  DROP CONSTRAINT nrv_run_line_count_check,
  DROP COLUMN version, DROP COLUMN posted_at, DROP COLUMN posted_by, DROP COLUMN journal_entry_id, DROP COLUMN journal_entry_year,
  DROP COLUMN journal_entry_number, DROP COLUMN reversed_by_run_id, DROP COLUMN reversal_entry_id, DROP COLUMN reversal_entry_year,
  DROP COLUMN reversal_entry_number,
  ADD CONSTRAINT nrv_run_status_check CHECK (status IN ('computed')),
  ADD CONSTRAINT nrv_run_line_count_check CHECK (line_count >= 1);
-- 000562's key check, as 000563's down leaves it (NOT VALID).
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment', 'lease_modification_gain', 'lease_modification_loss')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold):[0-9A-Z]{1,4}$') NOT VALID;
