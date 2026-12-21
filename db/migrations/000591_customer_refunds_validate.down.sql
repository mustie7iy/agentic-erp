-- 000590's checks, unvalidated again: dropped and added NOT VALID.
ALTER TABLE payments.payment DROP CONSTRAINT payment_customer_refund;
ALTER TABLE payments.payment ADD CONSTRAINT payment_customer_refund CHECK ((kind = 'refund') = (customer_refund_id IS NOT NULL)) NOT VALID;
ALTER TABLE payments.payment DROP CONSTRAINT payment_kind_check;
ALTER TABLE payments.payment ADD CONSTRAINT payment_kind_check CHECK (kind IN ('items', 'down_payment', 'refund')) NOT VALID;
ALTER TABLE ledger.item_reservation DROP CONSTRAINT item_reservation_owner_context_check;
ALTER TABLE ledger.item_reservation ADD CONSTRAINT item_reservation_owner_context_check
  CHECK (owner_context IN ('payments', 'receivables')) NOT VALID;
