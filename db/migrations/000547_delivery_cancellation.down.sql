-- Cancelled deliveries, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
-- The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery WHERE status = 'cancelled') THEN
    RAISE EXCEPTION 'cancelled outbound deliveries exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER outbound_delivery_cancelled_unissued ON shipping.outbound_delivery;
DROP FUNCTION shipping.outbound_delivery_cancelled_unissued();
REVOKE UPDATE (cancelled_date, cancellation_reason) ON shipping.outbound_delivery FROM erp_app;
-- 000529's validated check: no row is cancelled (the guard above).
ALTER TABLE shipping.outbound_delivery
  DROP CONSTRAINT outbound_delivery_cancelled,
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed', 'closed_short')),
  DROP CONSTRAINT outbound_delivery_cancellation_reason_check,
  DROP COLUMN cancellation_reason,
  DROP COLUMN cancelled_date;
