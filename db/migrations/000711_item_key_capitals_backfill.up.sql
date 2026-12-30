-- lkk (ADR-0087 As built): the capitals of the item keys recorded before
-- 000704, whose trigger writes them for every record entered since. A
-- migration of its own, so the price records and the catalog are read
-- while it runs: it holds no lock a read waits for (06 §6.4), where
-- 000704's, which adds the columns, would have been held for the whole
-- update. A write to either table waits until it has committed
-- (disabling a trigger locks out writers), which is accepted for master
-- data. price_immutable is held off for the one statement: the
-- backfill writes the capitals of the key and nothing that was
-- recorded. So is the catalog items' touch trigger, so the backfill
-- moves no item's version or updated_at. The updates read every tenant's
-- rows; master data, so one statement a table and not batches. Until it
-- has run, the pick list of item keys leaves an older record's key out:
-- a key without its capitals matches no search, the empty one included.
SET LOCAL row_security = off;
ALTER TABLE sales.price DISABLE TRIGGER price_immutable;
UPDATE sales.price SET item_key_norm = upper(item_key) WHERE item_key_norm IS NULL;
ALTER TABLE sales.price ENABLE TRIGGER price_immutable;
ALTER TABLE procurement.catalog_item DISABLE TRIGGER catalog_item_touch;
UPDATE procurement.catalog_item SET item_key_norm = upper(item_key) WHERE item_key_norm IS NULL;
ALTER TABLE procurement.catalog_item ENABLE TRIGGER catalog_item_touch;
