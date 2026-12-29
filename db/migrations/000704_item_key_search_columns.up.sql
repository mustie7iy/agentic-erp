-- lkk (ADR-0087 As built): the pick list of item keys finds the keys that
-- start with what was typed, whatever the case. An item key is free text
-- in the case it was entered in, and under row-level security a
-- comparison through upper() or LIKE is applied only after the tenant's
-- policy (neither is leakproof), so it reads every row; the capitals are
-- stored and compared with the starts-with operator, as a material's
-- number is (000696). A generated column, not a trigger with a backfill:
-- a price record is never updated (price_immutable), so its capitals
-- could not be written afterwards, and the key of a record does not
-- change. Adding the column rewrites the two tables once.
ALTER TABLE sales.price ADD COLUMN item_key_norm text GENERATED ALWAYS AS (upper(item_key)) STORED;
ALTER TABLE procurement.catalog_item ADD COLUMN item_key_norm text GENERATED ALWAYS AS (upper(item_key)) STORED;
