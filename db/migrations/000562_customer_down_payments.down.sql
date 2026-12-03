-- The revert is refused while a customer down payment exists or a company
-- names a customer down payment account: the previous version cannot hold
-- them (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.down_payment) OR EXISTS (SELECT FROM ledger.account_determination WHERE key = 'customer_down_payment')
     OR EXISTS (SELECT FROM ledger.account_determination_removal WHERE key = 'customer_down_payment') THEN
    RAISE EXCEPTION 'customer down payments exist or a company names a customer down payment account; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'receivables.down_payment.request' OR permission_b = 'receivables.down_payment.request';
DELETE FROM identity.role_permission WHERE permission_code = 'receivables.down_payment.request';
DELETE FROM ref.permission WHERE code = 'receivables.down_payment.request';
DROP TABLE receivables.down_payment;
DROP FUNCTION receivables.check_down_payment_change();

-- 000078's functions.
CREATE OR REPLACE FUNCTION ledger.check_special_gl_line() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE on_account boolean;
BEGIN
  SELECT EXISTS (SELECT FROM ledger.account_determination d WHERE d.tenant_id = NEW.tenant_id AND d.legal_entity_id = NEW.legal_entity_id
                 AND d.key = 'down_payment' AND d.account_id = NEW.account_id) INTO on_account;
  IF on_account <> (NEW.special_gl IS NOT DISTINCT FROM 'A') THEN
    RAISE EXCEPTION 'line % of entry % is on the down payment account exactly when it is a down payment (special G/L A)', NEW.line_no, NEW.journal_entry_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_line_special_gl_account';
  END IF;
  RETURN NULL;
END $$;
CREATE OR REPLACE FUNCTION ledger.check_down_payment_fixed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.key = 'down_payment' AND NEW.account_id IS DISTINCT FROM OLD.account_id THEN
    RAISE EXCEPTION 'the down payment account of legal entity % cannot change once determined', OLD.legal_entity_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'account_determination_down_payment_fixed';
  END IF;
  RETURN NEW;
END $$;

-- The checks go back to their state before: validated.
ALTER TABLE ledger.account_determination_removal DROP CONSTRAINT account_determination_removal_kept;
ALTER TABLE ledger.account_determination_removal ADD CONSTRAINT account_determination_removal_kept
  CHECK (key NOT IN ('gr_ir', 'down_payment', 'retained_earnings'));
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold):[0-9A-Z]{1,4}$');
