-- The characteristics of the profitability segment a goods movement's cost
-- of goods sold line carries (V158; ADR-0075 As built V158). An outbound
-- delivery's item keeps the key of the sales order item it delivers, as
-- the delivery keeps the order's customer, so that its goods issue can
-- give them to the ledger; a movement keeps the customer and the item key
-- its counter line was posted with, so that its reversal (602, 652 ...)
-- posts the same segment. Checked as a sales item's key is (000290).
-- Expand only: nullable columns without a default; deliveries and
-- movements written before keep NULL, and their lines carry no segment.
-- The checks are added NOT VALID, reading no row under the ALTER's lock,
-- and validated by 000594 (06 §6.4).
ALTER TABLE shipping.outbound_delivery_item ADD COLUMN item_key text,
  ADD CONSTRAINT outbound_delivery_item_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
ALTER TABLE inventory.movement ADD COLUMN customer_id uuid, ADD COLUMN item_key text,
  ADD CONSTRAINT movement_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
