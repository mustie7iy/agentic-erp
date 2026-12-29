DROP TRIGGER catalog_item_key_norm ON procurement.catalog_item;
DROP TRIGGER price_item_key_norm ON sales.price;
DROP FUNCTION platform.item_key_norm();
ALTER TABLE procurement.catalog_item DROP COLUMN item_key_norm;
ALTER TABLE sales.price DROP COLUMN item_key_norm;
