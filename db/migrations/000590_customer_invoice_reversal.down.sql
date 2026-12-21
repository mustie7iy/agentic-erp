-- The revert is refused while an invoice was reversed: the previous
-- version reverses credit and debit memos alone, and the reversals'
-- entries stay in the ledger.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_invoice WHERE status = 'reversed' AND kind = 'invoice') THEN
    RAISE EXCEPTION 'reversed customer invoices exist: 000590 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reversed,
  ADD CONSTRAINT customer_invoice_reversed CHECK (
    (status = 'reversed') = (reversal_entry_id IS NOT NULL)
    AND (reversal_entry_id IS NULL) = (reversal_entry_year IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_date IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_reason IS NULL)
    AND (reversal_reason IS NULL OR (length(reversal_reason) BETWEEN 1 AND 200 AND btrim(reversal_reason) <> ''))
    AND (status <> 'reversed' OR (kind IN ('credit_memo', 'debit_memo') AND (source_document_id IS NULL OR kind = 'debit_memo')
      AND reversal_date >= posting_date)));
