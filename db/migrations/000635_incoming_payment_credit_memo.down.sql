-- Reverts 000635. Refused while a payment credited an item's difference by
-- a credit memo: the previous version would show that item as paid in
-- full by the receipt and the memo's item, and lose which memo credited
-- it and why.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.incoming_payment_item WHERE credit_memo_id IS NOT NULL) THEN
    RAISE EXCEPTION 'receivables holds items whose difference a credit memo credited: reverting would lose which memo and why'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP INDEX receivables.incoming_payment_item_credit_memo_idx;
ALTER TABLE receivables.incoming_payment_item DROP CONSTRAINT incoming_payment_item_credit_memo, DROP CONSTRAINT incoming_payment_item_credit_memo_fk,
  DROP COLUMN credit_memo_reason_text, DROP COLUMN credit_memo_reason, DROP COLUMN credit_memo_amount, DROP COLUMN credit_memo_id;
