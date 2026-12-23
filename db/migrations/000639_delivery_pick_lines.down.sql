-- Batches named at picking, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
-- An item's pick number alone holds nothing the previous version needs.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_pick_line) THEN
    RAISE EXCEPTION 'outbound deliveries'' picks name batches; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE shipping.outbound_delivery_pick_line;
REVOKE UPDATE (pick_no) ON shipping.outbound_delivery_item FROM erp_app;
ALTER TABLE shipping.outbound_delivery_item DROP COLUMN pick_no;
