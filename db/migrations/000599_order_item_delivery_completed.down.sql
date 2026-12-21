-- Items completed by hand, which the previous version would read as open,
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.purchase_order_item_completion) THEN
    RAISE EXCEPTION 'purchase order items were set delivery completed by hand; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE procurement.purchase_order_item_completion;
DROP FUNCTION procurement.check_item_completion();
