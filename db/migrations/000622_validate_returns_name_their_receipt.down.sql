-- A validated constraint cannot be marked unvalidated again: the down
-- restores 000621's state by adding both back NOT VALID.
ALTER TABLE procurement.goods_movement_item
  DROP CONSTRAINT goods_movement_item_receipt_pair,
  ADD CONSTRAINT goods_movement_item_receipt_pair CHECK ((receipt_movement_id IS NULL) = (receipt_item_no IS NULL)) NOT VALID,
  DROP CONSTRAINT goods_movement_item_receipt_fkey,
  ADD CONSTRAINT goods_movement_item_receipt_fkey FOREIGN KEY (tenant_id, receipt_movement_id, receipt_item_no)
    REFERENCES procurement.goods_movement_item (tenant_id, goods_movement_id, item_no) NOT VALID;
