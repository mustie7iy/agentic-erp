-- Catalog items with a later price, which the previous version cannot
-- hold (it knows the loaded price alone), are refused rather than
-- dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.catalog_item_price WHERE valid_from IS NOT NULL) THEN
    RAISE EXCEPTION 'catalog items with a later price exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER catalog_item_first_price ON procurement.catalog_item;
DROP FUNCTION procurement.catalog_item_first_price();
DROP TABLE procurement.catalog_item_price;
DROP FUNCTION procurement.end_catalog_item_price();
