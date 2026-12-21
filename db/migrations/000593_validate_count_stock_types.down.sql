-- A validated check cannot be marked unvalidated again: the down restores
-- 000592's state by adding the check back NOT VALID.
ALTER TABLE inventory.count_item
  DROP CONSTRAINT count_item_stock_type_check,
  ADD CONSTRAINT count_item_stock_type_check CHECK (stock_type IN ('unrestricted', 'quality_inspection', 'blocked')) NOT VALID;
