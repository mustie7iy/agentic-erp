SET LOCAL row_security = off; -- the down migration deletes every tenant's fixed amounts (06 §6.4)
DROP INDEX sales.price_by_amount;
-- Fixed amounts are neither prices nor discounts: the previous version
-- would read them as prices without a price, so they go with the column
-- that made them. Items priced with one keep it in their conditions.
ALTER TABLE sales.price DISABLE TRIGGER price_immutable;
DELETE FROM sales.price WHERE amount IS NOT NULL;
ALTER TABLE sales.price ENABLE TRIGGER price_immutable;
ALTER TABLE sales.price
  DROP CONSTRAINT price_amount_unscaled,
  DROP CONSTRAINT price_or_percent,
  DROP COLUMN amount;
ALTER TABLE sales.price
  ADD CONSTRAINT price_or_percent CHECK (
    (percent IS NULL AND uom_code IS NOT NULL AND currency IS NOT NULL AND unit_price IS NOT NULL AND price_unit IS NOT NULL)
    OR (percent IS NOT NULL AND condition_type IS NOT NULL AND uom_code IS NULL AND currency IS NULL AND unit_price IS NULL AND price_unit IS NULL));
