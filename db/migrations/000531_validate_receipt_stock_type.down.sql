-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000530's state by adding it back NOT VALID.
ALTER TABLE procurement.goods_movement_item
  DROP CONSTRAINT goods_movement_item_stock_type,
  ADD CONSTRAINT goods_movement_item_stock_type CHECK (stock_type IN ('unrestricted', 'quality_inspection', 'blocked')) NOT VALID;
