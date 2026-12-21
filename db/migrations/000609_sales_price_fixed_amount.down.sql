-- Reverses 000609. A down migration loses no data (06 §6.4): price
-- records are never changed or deleted, and the previous version would
-- read a fixed amount as a price without a price, so the revert is
-- refused while any tenant holds one (price_fixed_amounts_kept).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.price WHERE amount IS NOT NULL) THEN
    RAISE EXCEPTION 'fixed amounts are recorded: reverting 000609 would lose them (price_fixed_amounts_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'price_fixed_amounts_kept';
  END IF;
END $$;
DROP INDEX sales.price_by_amount;
ALTER TABLE sales.price
  DROP CONSTRAINT price_amount_unscaled,
  DROP CONSTRAINT price_or_percent,
  DROP COLUMN amount;
ALTER TABLE sales.price
  ADD CONSTRAINT price_or_percent CHECK (
    (percent IS NULL AND uom_code IS NOT NULL AND currency IS NOT NULL AND unit_price IS NOT NULL AND price_unit IS NOT NULL)
    OR (percent IS NOT NULL AND condition_type IS NOT NULL AND uom_code IS NULL AND currency IS NULL AND unit_price IS NULL AND price_unit IS NULL));
