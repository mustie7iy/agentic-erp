-- Returns that name their goods receipt, which the previous version
-- cannot hold (it would value their reversals' stock as before but lose
-- what they return), are refused rather than dropped (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.goods_movement_item WHERE receipt_movement_id IS NOT NULL) THEN
    RAISE EXCEPTION 'returns to the supplier name their goods receipts; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER goods_movement_item_returned_receipt ON procurement.goods_movement_item;
DROP FUNCTION procurement.check_returned_receipt();
DROP INDEX procurement.goods_movement_item_by_receipt;
ALTER TABLE procurement.goods_movement_item
  DROP CONSTRAINT goods_movement_item_receipt_fkey,
  DROP CONSTRAINT goods_movement_item_receipt_pair,
  DROP COLUMN receipt_item_no,
  DROP COLUMN receipt_movement_id;
