-- Validates the check and foreign key 000621 added NOT VALID (V376; 06
-- §6.4): every row the previous version wrote names no receipt.
ALTER TABLE procurement.goods_movement_item VALIDATE CONSTRAINT goods_movement_item_receipt_pair;
ALTER TABLE procurement.goods_movement_item VALIDATE CONSTRAINT goods_movement_item_receipt_fkey;
