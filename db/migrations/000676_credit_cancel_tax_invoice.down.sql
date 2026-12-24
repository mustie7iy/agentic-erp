-- 000676 reverted. Refused while a credit memo request names the tax
-- invoice its cancellation posted or a debit memo names a reference: the
-- previous version knows neither, and the documents stay in receivables
-- and the ledger (a down migration loses no data, 06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.credit_memo_request WHERE cancellation_invoice_id IS NOT NULL)
      OR EXISTS (SELECT FROM receivables.customer_invoice WHERE kind = 'debit_memo' AND reference_invoice_id IS NOT NULL) THEN
    RAISE EXCEPTION 'credit memo requests cancelled by a tax invoice or debit memos naming a reference exist: 000676 cannot be reverted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- customer_invoice_reference_on_credit as 000276 made it.
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reference_on_credit,
  ADD CONSTRAINT customer_invoice_reference_on_credit CHECK (reference_invoice_id IS NULL OR kind = 'credit_memo');
REVOKE UPDATE (cancellation_invoice_id, cancellation_invoice_number) ON sales.credit_memo_request FROM erp_app;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_cancellation_invoice,
  DROP COLUMN cancellation_invoice_number,
  DROP COLUMN cancellation_invoice_id;
