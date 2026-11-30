-- Plants that send receipts into quality inspection and goods receipt
-- items that moved another stock type than unrestricted, which the
-- previous version cannot hold (it reads every receipt as unrestricted),
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.plant_data WHERE receipts_to_quality_inspection)
      OR EXISTS (SELECT FROM procurement.goods_movement_item WHERE stock_type <> 'unrestricted') THEN
    RAISE EXCEPTION 'plants send receipts into quality inspection or goods receipts moved stock other than unrestricted; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE procurement.goods_movement_item DROP CONSTRAINT goods_movement_item_stock_type, DROP COLUMN stock_type;
REVOKE UPDATE (receipts_to_quality_inspection) ON materials.plant_data FROM erp_app;
ALTER TABLE materials.plant_data DROP COLUMN receipts_to_quality_inspection;
