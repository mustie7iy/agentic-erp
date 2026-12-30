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

-- The records there already get their capitals in 000711, a migration of
-- its own: this one's lock on the two tables, which adding a column
-- takes, is then held for no longer than the statements above.
