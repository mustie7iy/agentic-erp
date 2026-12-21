-- Validates 000592's stock type check (V356): every row the previous
-- version wrote holds the default.
ALTER TABLE inventory.count_item VALIDATE CONSTRAINT count_item_stock_type_check;
