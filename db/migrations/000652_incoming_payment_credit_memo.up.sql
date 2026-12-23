-- Payment differences credited by a credit memo (V012; ADR-0063 As built
-- V012; 03-data-model §3.26; the product owner's decision of 2026-12-21):
-- what an item is paid short by and its reason writes off is, where the
-- company's country reduces the output tax for the reason's kind
-- (companies[].tax_settings.payment_differences), a customer credit memo
-- crediting the item's invoice, posted with the payment and applied as one
-- of its items. credit_memo_id names that memo (receivables'
-- customer_invoice), credit_memo_amount what it credited, in the payment's
-- currency, which is the invoice's, and credit_memo_reason (with an
-- optional free text) the reason's code. The memo's own open item is a
-- later item of the same payment.
--
-- Expand only (06 §6.4): nullable columns, a foreign key and a check,
-- which the previous version neither reads nor writes, so every existing
-- row holds them.
ALTER TABLE receivables.incoming_payment_item
  ADD COLUMN credit_memo_id uuid,
  ADD COLUMN credit_memo_amount bigint,
  ADD COLUMN credit_memo_reason text CONSTRAINT incoming_payment_item_credit_memo_reason_length CHECK (length(credit_memo_reason) BETWEEN 1 AND 40),
  ADD COLUMN credit_memo_reason_text text CONSTRAINT incoming_payment_item_credit_memo_text_length CHECK (length(credit_memo_reason_text) BETWEEN 1 AND 200),
  ADD CONSTRAINT incoming_payment_item_credit_memo_fk FOREIGN KEY (tenant_id, credit_memo_id) REFERENCES receivables.customer_invoice (tenant_id, id),
  -- A credited difference is the memo, its amount and its reason together,
  -- on an item the customer owed (a debit), more than zero and less than
  -- it, and never beside a residual item, a write-off or a cash discount
  -- of the same item.
  ADD CONSTRAINT incoming_payment_item_credit_memo CHECK (
    (credit_memo_id IS NULL) = (credit_memo_amount IS NULL) AND (credit_memo_id IS NULL) = (credit_memo_reason IS NULL)
    AND (credit_memo_reason_text IS NULL OR credit_memo_id IS NOT NULL)
    AND (credit_memo_id IS NULL OR (credit_memo_amount > 0 AND credit_memo_amount < amount AND residual_amount IS NULL AND write_off_amount IS NULL
      AND cash_discount IS NULL)));
-- The foreign key's referencing side, for a memo's payment item.
CREATE INDEX incoming_payment_item_credit_memo_idx ON receivables.incoming_payment_item (tenant_id, credit_memo_id) WHERE credit_memo_id IS NOT NULL;
