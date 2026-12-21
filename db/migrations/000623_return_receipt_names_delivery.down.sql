-- Return receipts that name the delivery they return, which the previous
-- version cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.return_receipt_item_delivery) THEN
    RAISE EXCEPTION 'return receipts name the deliveries they return; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE sales.return_receipt_item_delivery;
DROP FUNCTION sales.check_returned_delivery();
