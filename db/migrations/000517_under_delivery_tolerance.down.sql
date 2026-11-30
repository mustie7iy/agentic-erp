-- Items with an under-delivery tolerance, which the previous version
-- cannot hold, are refused rather than dropped (06 §6.4: a down migration
-- loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.purchase_order_item WHERE under_delivery_pct <> 0) THEN
    RAISE EXCEPTION 'purchase order items with an under-delivery tolerance exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE procurement.purchase_order_item DROP COLUMN under_delivery_pct;
