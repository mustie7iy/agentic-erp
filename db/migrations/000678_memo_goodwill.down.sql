-- 000678 reverted. Refused while a company names a goodwill expense
-- account or a request names what 000678 added: the previous version
-- cannot hold them (a down migration loses no data, 06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM ledger.account_determination WHERE key = 'goodwill_expense')
      OR EXISTS (SELECT FROM ledger.account_determination_removal WHERE key = 'goodwill_expense')
      OR EXISTS (SELECT FROM sales.credit_memo_request WHERE credit_tax IS NOT NULL OR event_date IS NOT NULL OR tax_document_deadline IS NOT NULL) THEN
    RAISE EXCEPTION 'a company names a goodwill expense account or a credit memo request names its tax choice, event or deadline: 000678 cannot be reverted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (tax_document_deadline) ON sales.credit_memo_request FROM erp_app;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_tax_document_deadline,
  DROP CONSTRAINT credit_memo_request_event_date,
  DROP CONSTRAINT credit_memo_request_credit_tax,
  DROP COLUMN tax_document_deadline,
  DROP COLUMN event_date,
  DROP COLUMN credit_tax;
-- account_determination_key_check as 000661 made it, validated by 000662.
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment', 'lease_modification_gain', 'lease_modification_loss')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold|write_down|write_down_allowance):[0-9A-Z]{1,4}$');
