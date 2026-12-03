-- Counts of serial numbers, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.count_serial) THEN
    RAISE EXCEPTION 'counts of serial numbers exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER count_item_reason_exchange ON inventory.count_item;
DROP FUNCTION inventory.count_item_reason_exchange();
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_reason_check;
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_reason_check CHECK (reason_code IS NULL OR (counted_quantity IS NOT NULL AND counted_quantity <> book_quantity));
DROP TABLE inventory.count_serial;
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_of_material;
