-- Goods receipts into quality inspection (S1c4; ADR-0082 As built S1c4;
-- 03-data-model §3.9, §3.34): a material at a plant may send its
-- purchase order receipts into quality inspection stock
-- (receipts_to_quality_inspection; SAP MARC's INSMK, "post to inspection
-- stock", from memory), and a goods movement's item of a stock item names
-- the stock type its material document's line moved (stock_type), a
-- reversal's its original's: unrestricted, quality_inspection or blocked,
-- as inventory.movement.stock_type (000513). An item that is no stock item,
-- and a stock item received before this version, names none. Expand only
-- (06 §6.4): a column with a default the previous version never sets and a
-- nullable one it neither reads nor writes, whose check it always passes,
-- added NOT VALID (validated by 000531).
ALTER TABLE materials.plant_data ADD COLUMN receipts_to_quality_inspection boolean NOT NULL DEFAULT false;
GRANT UPDATE (receipts_to_quality_inspection) ON materials.plant_data TO erp_app;

ALTER TABLE procurement.goods_movement_item
  ADD COLUMN stock_type text,
  ADD CONSTRAINT goods_movement_item_stock_type CHECK (stock_type IN ('unrestricted', 'quality_inspection', 'blocked')) NOT VALID;
