-- A purchase order item bought from the catalog (V219; ADR-0071 As built
-- V219): the catalog item of the requisition item it was ordered from,
-- which an order a catalog requisition became at its approval (V216,
-- ADR-0071 §7) records, so spend reads by catalog item (spend_lines).
-- Expand only (06 §6.4): the column is nullable without a default,
-- rewriting nothing, and its foreign key is added NOT VALID, reading none
-- of the rows under the lock; 000596 validates it. The previous release
-- neither sets nor changes it: an order item it writes names no catalog
-- item, which is what it bought.
ALTER TABLE procurement.purchase_order_item
  ADD COLUMN catalog_item_id uuid,
  ADD CONSTRAINT purchase_order_item_catalog_item_fkey FOREIGN KEY (tenant_id, catalog_item_id)
    REFERENCES procurement.catalog_item (tenant_id, id) NOT VALID;
