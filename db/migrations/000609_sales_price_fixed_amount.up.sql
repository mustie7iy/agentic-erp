-- Fixed-amount conditions (V265; ADR-0067 §11, As built V265;
-- 03-data-model §3.29): a price record of a condition type of kind
-- discount_amount or surcharge_amount is a fixed amount, in minor units of
-- its currency, more than zero, that an item of the item key takes off its
-- value or adds to it once, whatever its quantity (SAP's calculation type
-- "fixed amount", from memory). It has a currency and an amount and
-- nothing of a price or a discount: no unit, price, price unit or percent,
-- and no scale. Expand only (06 §6.4): a column the previous version
-- neither reads nor writes, null on its rows, and a rule that keeps its
-- two kinds of record as they were; it finds no fixed amount, which has
-- no unit and no percent, when it prices an item. Its rows are another
-- matter during a rolling upgrade: the previous version's list and read
-- of prices show a fixed amount as a price without a unit, a price or
-- its amount, until it is replaced.
ALTER TABLE sales.price
  ADD COLUMN amount bigint CONSTRAINT price_amount_positive CHECK (amount > 0),
  DROP CONSTRAINT price_or_percent;
ALTER TABLE sales.price
  -- A record is a price (a unit, a currency, a price per a price unit), a
  -- discount of a condition type (a percent) or a fixed amount of a
  -- condition type (a currency and an amount), never a mix.
  ADD CONSTRAINT price_or_percent CHECK (
    (percent IS NULL AND amount IS NULL AND uom_code IS NOT NULL AND currency IS NOT NULL AND unit_price IS NOT NULL AND price_unit IS NOT NULL)
    OR (percent IS NOT NULL AND amount IS NULL AND condition_type IS NOT NULL AND uom_code IS NULL AND currency IS NULL AND unit_price IS NULL
      AND price_unit IS NULL)
    OR (amount IS NOT NULL AND percent IS NULL AND condition_type IS NOT NULL AND currency IS NOT NULL AND uom_code IS NULL AND unit_price IS NULL
      AND price_unit IS NULL)),
  -- A fixed amount has no scale: its amount is what every item takes.
  ADD CONSTRAINT price_amount_unscaled CHECK (amount IS NULL OR scale_basis IS NULL);
-- The fixed amounts of an item key by their type, the latest first.
CREATE INDEX price_by_amount ON sales.price (tenant_id, legal_entity_id, item_key, condition_type, valid_from DESC, id)
  WHERE amount IS NOT NULL;
