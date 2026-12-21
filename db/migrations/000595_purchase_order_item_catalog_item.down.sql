-- The previous release reads no order item's catalog item: dropping the
-- column would lose which spend was bought from the catalog, so the down
-- refuses while an order item names one (06 §6.4: a down migration loses
-- no data). Row-level security is off so every tenant's rows are read.
SET LOCAL row_security = off;
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.purchase_order_item WHERE catalog_item_id IS NOT NULL) THEN
    RAISE EXCEPTION 'order items name catalog items; 000595 cannot be reverted without losing them (purchase_order_item_catalog_items_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'purchase_order_item_catalog_items_kept';
  END IF;
END $$;

ALTER TABLE procurement.purchase_order_item
  DROP CONSTRAINT purchase_order_item_catalog_item_fkey,
  DROP COLUMN catalog_item_id;
