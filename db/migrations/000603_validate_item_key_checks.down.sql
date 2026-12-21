-- A validated constraint cannot be marked unvalidated again: the down
-- restores 000601's and 000602's state by adding the checks back NOT VALID.
ALTER TABLE receivables.customer_invoice_item DROP CONSTRAINT customer_invoice_item_item_key_check,
  ADD CONSTRAINT customer_invoice_item_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
ALTER TABLE shipping.outbound_delivery_item DROP CONSTRAINT outbound_delivery_item_item_key_check,
  ADD CONSTRAINT outbound_delivery_item_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
ALTER TABLE inventory.movement DROP CONSTRAINT movement_item_key_check,
  ADD CONSTRAINT movement_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
