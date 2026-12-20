-- Validates 000591's foreign key in a transaction of its own (V219): the
-- scan takes no lock that blocks reads or writes of order items.
ALTER TABLE procurement.purchase_order_item VALIDATE CONSTRAINT purchase_order_item_catalog_item_fkey;
