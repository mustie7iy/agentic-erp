-- A catalog item's prices with their validity (T84e; ADR-0071 As built
-- T84e; 03-data-model §3.8): an item's price per its price unit, in its
-- currency, is a list of periods, each valid from a day until the day
-- before the next one starts, the last open-ended. The price the item was
-- loaded with is the first period, valid since the item was loaded: it
-- has no valid_from, since the database does not know the company's time
-- zone, and no day before the item was loaded prices anything. A later
-- price starts on a day after the company's day and ends the open period
-- the day before; a period already valid is never changed. Periods of one item
-- never overlap (catalog_item_price_overlap), a period is ended once
-- (catalog_item_price_ended), and nothing else of a period changes
-- (column privileges); no period is deleted.
--
-- Expand and migrate (06-engineering-process §6.4): a new table, filled
-- with the first period of every item there is (row_security off, so
-- every tenant's items; under a role that does not bypass row-level
-- security this fails rather than fill none). The first period of an item
-- loaded later is inserted by catalog_item_first_price, the one path for
-- both releases: the previous one, which loads items during the rollout
-- and knows nothing of periods, and this one. catalog_item.unit_price
-- stays the price the item was loaded with (it is immutable) and is read
-- by nothing but that trigger, so there is nothing to contract.
SET LOCAL row_security = off;

CREATE TABLE procurement.catalog_item_price (
  tenant_id        uuid NOT NULL,
  id               uuid NOT NULL,
  catalog_item_id  uuid NOT NULL,
  valid_from       date,               -- null: the price the item was loaded with, valid since then
  valid_to         date,               -- the last day; null: until a later price starts
  unit_price       bigint NOT NULL CONSTRAINT catalog_item_price_unit_price_check CHECK (unit_price > 0),  -- minor units of the item's currency, per its price_unit
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT catalog_item_price_item_fkey FOREIGN KEY (tenant_id, catalog_item_id) REFERENCES procurement.catalog_item (tenant_id, id),
  CONSTRAINT catalog_item_price_dates CHECK (valid_to >= valid_from),
  CONSTRAINT catalog_item_price_overlap EXCLUDE USING gist (tenant_id WITH =, catalog_item_id WITH =, daterange(valid_from, valid_to, '[]') WITH &&)
);
-- An item's or a page of items' prices, in the order they are valid in
-- (the exclusion's GiST index does not serve = ANY).
CREATE INDEX catalog_item_price_of ON procurement.catalog_item_price (tenant_id, catalog_item_id, valid_from);
COMMENT ON TABLE procurement.catalog_item_price IS
  'A catalog item''s price per period (T84e): valid from valid_from (null: since the item was loaded) to valid_to (inclusive; null: open-ended)';

-- A period is ended once, by the price that follows it; its price and its
-- start never change.
CREATE FUNCTION procurement.end_catalog_item_price() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.valid_to IS NOT NULL OR NEW.valid_to IS NULL THEN
    RAISE EXCEPTION 'catalog_item_price_ended: a price period is ended once and stays ended'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'catalog_item_price_ended';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER catalog_item_price_ended BEFORE UPDATE ON procurement.catalog_item_price
  FOR EACH ROW EXECUTE FUNCTION procurement.end_catalog_item_price();

-- The first period of an item is its loaded price, whichever release
-- loads it.
CREATE FUNCTION procurement.catalog_item_first_price() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO procurement.catalog_item_price (tenant_id, id, catalog_item_id, unit_price, created_by)
    VALUES (NEW.tenant_id, gen_random_uuid(), NEW.id, NEW.unit_price, NEW.created_by);
  RETURN NULL;
END $$;
CREATE TRIGGER catalog_item_first_price AFTER INSERT ON procurement.catalog_item
  FOR EACH ROW EXECUTE FUNCTION procurement.catalog_item_first_price();

SELECT platform.secure_table('procurement.catalog_item_price'::regclass);
GRANT UPDATE (valid_to) ON procurement.catalog_item_price TO erp_app;

INSERT INTO procurement.catalog_item_price (tenant_id, id, catalog_item_id, unit_price, created_at, created_by)
  SELECT tenant_id, gen_random_uuid(), id, unit_price, created_at, created_by FROM procurement.catalog_item;
