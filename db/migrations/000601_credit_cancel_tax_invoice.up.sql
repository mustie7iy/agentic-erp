-- A posted credit cancelled by an additional tax invoice (V307b; ADR-0067
-- and ADR-0063 As built V307b; 03-data-model §3.29): where the company's
-- country pack carries the memo rules (tax_settings.memos, the product
-- owner's direction of 2026-12-23, to be confirmed by the tax adviser), a
-- credit memo that was issued to the customer or reported is never
-- reversed: cancelling its request posts a customer debit memo naming it,
-- which gives back its tax at its rate, and the request names that
-- document. Receivables lets a debit memo another context enters from its
-- document name the document it corrects (the credit memo here, the
-- invoice for V302b's debit), as only a credit memo did.
--
-- Expand (06 §6.4): two nullable columns with their check and the update
-- grant, and the reference check widened, all NOT VALID, reading no row
-- under the lock (every row satisfies them: no request names such a
-- document and no debit memo a reference), which 000602 validates. The
-- previous version never writes the columns nor a debit memo's reference.
ALTER TABLE sales.credit_memo_request
  ADD COLUMN cancellation_invoice_id uuid,      -- receivables context: the additional tax invoice the cancellation posted
  ADD COLUMN cancellation_invoice_number text CHECK (length(cancellation_invoice_number) BETWEEN 1 AND 40),
  -- Named by id and number together, and by a cancelled request alone.
  ADD CONSTRAINT credit_memo_request_cancellation_invoice CHECK (
    (cancellation_invoice_id IS NULL) = (cancellation_invoice_number IS NULL)
    AND (cancellation_invoice_id IS NULL OR status = 'cancelled')) NOT VALID;
GRANT UPDATE (cancellation_invoice_id, cancellation_invoice_number) ON sales.credit_memo_request TO erp_app;

-- A credit memo names the invoice it credits; a debit memo entered from
-- another context's document may name the document it corrects.
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reference_on_credit,
  ADD CONSTRAINT customer_invoice_reference_on_credit CHECK (
    reference_invoice_id IS NULL OR kind = 'credit_memo' OR (kind = 'debit_memo' AND source_document_id IS NOT NULL)) NOT VALID;
