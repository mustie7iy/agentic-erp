-- Validates the item key checks 000601 and 000602 added NOT VALID
-- (V158; 06 §6.4): a scan under SHARE UPDATE EXCLUSIVE, which leaves the
-- tables' reads and writes running.
ALTER TABLE receivables.customer_invoice_item VALIDATE CONSTRAINT customer_invoice_item_item_key_check;
ALTER TABLE shipping.outbound_delivery_item VALIDATE CONSTRAINT outbound_delivery_item_item_key_check;
ALTER TABLE inventory.movement VALIDATE CONSTRAINT movement_item_key_check;
