-- Validates the checks 000627 added NOT VALID (06 §6.4).
ALTER TABLE payments.payment VALIDATE CONSTRAINT payment_kind_check;
ALTER TABLE payments.payment VALIDATE CONSTRAINT payment_customer_refund;
ALTER TABLE ledger.item_reservation VALIDATE CONSTRAINT item_reservation_owner_context_check;
