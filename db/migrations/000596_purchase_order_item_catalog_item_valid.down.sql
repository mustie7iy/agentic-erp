-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000595's state by adding it back NOT VALID.
ALTER TABLE procurement.purchase_order_item DROP CONSTRAINT purchase_order_item_catalog_item_fkey;
ALTER TABLE procurement.purchase_order_item ADD CONSTRAINT purchase_order_item_catalog_item_fkey FOREIGN KEY (tenant_id, catalog_item_id)
  REFERENCES procurement.catalog_item (tenant_id, id) NOT VALID;
