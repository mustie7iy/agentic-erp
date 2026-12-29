-- lkk (ADR-0087 As built): the pick list of item keys finds the keys that
-- start with what was typed, whatever the case. An item key is free text
-- in the case it was entered in, and under row-level security a
-- comparison through upper() or LIKE is applied only after the tenant's
-- policy (neither is leakproof), so it reads every row; the capitals are
-- stored and compared with the starts-with operator, as a material's
-- number is (000696). Nullable columns written by a trigger, so no table
-- is rewritten (06 §6.4).
ALTER TABLE sales.price ADD COLUMN item_key_norm text;
ALTER TABLE procurement.catalog_item ADD COLUMN item_key_norm text;

CREATE FUNCTION platform.item_key_norm() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.item_key_norm := upper(NEW.item_key);
  RETURN NEW;
END $$;
-- A price record is never updated (price_immutable), so its capitals are
-- written when it is entered; a catalog item's on every write.
CREATE TRIGGER price_item_key_norm BEFORE INSERT ON sales.price FOR EACH ROW EXECUTE FUNCTION platform.item_key_norm();
CREATE TRIGGER catalog_item_key_norm BEFORE INSERT OR UPDATE ON procurement.catalog_item FOR EACH ROW EXECUTE FUNCTION platform.item_key_norm();

-- The records there already. price_immutable is held off for the one
-- statement: the backfill writes the capitals of the key and nothing that
-- was recorded. So is the catalog items' touch trigger, so the backfill
-- moves no item's version or updated_at. The updates read every tenant's
-- rows; master data, so one statement a table.
SET LOCAL row_security = off;
ALTER TABLE sales.price DISABLE TRIGGER price_immutable;
UPDATE sales.price SET item_key_norm = upper(item_key) WHERE item_key_norm IS NULL;
ALTER TABLE sales.price ENABLE TRIGGER price_immutable;
ALTER TABLE procurement.catalog_item DISABLE TRIGGER catalog_item_touch;
UPDATE procurement.catalog_item SET item_key_norm = upper(item_key) WHERE item_key_norm IS NULL;
ALTER TABLE procurement.catalog_item ENABLE TRIGGER catalog_item_touch;
