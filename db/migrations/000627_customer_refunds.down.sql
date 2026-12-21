-- The revert is refused while a customer refund exists or a run paid or
-- left out one: the previous version cannot hold them (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_refund) OR EXISTS (SELECT FROM payments.payment WHERE kind = 'refund')
     OR EXISTS (SELECT FROM payments.refund_exclusion) OR EXISTS (SELECT FROM ledger.item_reservation WHERE owner_context = 'receivables') THEN
    RAISE EXCEPTION 'customer refunds exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE payments.refund_exclusion;
ALTER TABLE ledger.item_reservation DROP CONSTRAINT item_reservation_owner_context_check;
ALTER TABLE ledger.item_reservation ADD CONSTRAINT item_reservation_owner_context_check CHECK (owner_context IN ('payments'));
ALTER TABLE payments.payment DROP CONSTRAINT payment_customer_refund;
ALTER TABLE payments.payment DROP CONSTRAINT payment_kind_check;
ALTER TABLE payments.payment ADD CONSTRAINT payment_kind_check CHECK (kind IN ('items', 'down_payment'));
ALTER TABLE payments.payment DROP COLUMN customer_refund_id;
DELETE FROM identity.sod_rule WHERE permission_a = 'receivables.refund.request' OR permission_b = 'receivables.refund.request';
DELETE FROM identity.role_permission WHERE permission_code = 'receivables.refund.request';
DELETE FROM ref.permission WHERE code = 'receivables.refund.request';
DROP TABLE receivables.customer_refund_item;
DROP TABLE receivables.customer_refund;
DROP FUNCTION receivables.check_customer_refund_change();
