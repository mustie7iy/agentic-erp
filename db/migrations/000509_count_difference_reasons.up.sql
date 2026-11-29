-- Reasons on physical inventory differences (S2d3; ADR-0082 As built
-- S2d3, 03-data-model §3.35): an item's count names why it differs from
-- the book, a reason the tenant configures for the movement type its
-- difference posts (701 a gain, 702 a loss; configuration
-- inventory.movement_types[].reasons, SAP's reason for an inventory
-- difference, ISEG-GRUND, from memory). The reason goes with the count:
-- entered with it, kept with it as an earlier count when the item is sent
-- for a recount, and carried onto the line of the material document the
-- difference posts (inventory.movement.reason_code, 000507). A count equal
-- to the book moves nothing and names none. Expand only (06 §6.4): two
-- nullable columns the previous version neither reads nor writes, and
-- triggers that refuse nothing the previous version writes on its own
-- rows. While a release rolls, a previous version's recount of a count a
-- new version entered with a reason does not copy the reason, and
-- count_item_recount_check refuses it: it fails closed, losing nothing,
-- and succeeds once every replica runs this version.
ALTER TABLE inventory.count_item
  ADD COLUMN reason_code text CONSTRAINT count_item_reason_code_check CHECK (reason_code ~ '^[A-Z0-9_]{1,10}$'),
  ADD CONSTRAINT count_item_reason_check CHECK (reason_code IS NULL OR (counted_quantity IS NOT NULL AND counted_quantity <> book_quantity));
GRANT UPDATE (reason_code) ON inventory.count_item TO erp_app;

ALTER TABLE inventory.count_item_recount
  ADD COLUMN reason_code text CONSTRAINT count_item_recount_reason_code_check CHECK (reason_code ~ '^[A-Z0-9_]{1,10}$');

-- An earlier count is the item's count as it is now, its reason with it.
CREATE OR REPLACE FUNCTION inventory.count_item_recount_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM inventory.count_item i WHERE i.tenant_id = NEW.tenant_id AND i.count_document_id = NEW.count_document_id
      AND i.item_no = NEW.item_no AND i.open AND i.difference IS NULL AND i.recounts + 1 = NEW.count_no
      AND (i.counted_quantity, i.entry_quantity, i.entry_uom_code, i.counted_at, i.counted_by, i.counted_by_name, i.reason_code)
        IS NOT DISTINCT FROM (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at, NEW.counted_by, NEW.counted_by_name,
          NEW.reason_code)) THEN
    RAISE EXCEPTION 'count_item_recount_check: count document % item %: count % is not the open item''s count', NEW.count_document_id, NEW.item_no,
      NEW.count_no USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_recount_check';
  END IF;
  RETURN NEW;
END $$;

-- The count's reason goes with it, as its name does: set with it, never
-- changed after, and taken off with it by a recount that keeps it.
CREATE OR REPLACE FUNCTION inventory.count_item_once() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  recounted boolean := OLD.counted_quantity IS NOT NULL AND NEW.counted_quantity IS NULL AND OLD.open AND OLD.difference IS NULL
    AND NEW.recounts = OLD.recounts + 1
    AND EXISTS (SELECT FROM inventory.count_item_recount r WHERE r.tenant_id = OLD.tenant_id AND r.count_document_id = OLD.count_document_id
      AND r.item_no = OLD.item_no AND r.count_no = NEW.recounts);
BEGIN
  IF (OLD.counted_quantity IS NOT NULL AND NOT recounted AND (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at,
        NEW.counted_by, NEW.counted_by_name, NEW.reason_code) IS DISTINCT FROM (OLD.counted_quantity, OLD.entry_quantity, OLD.entry_uom_code,
        OLD.counted_at, OLD.counted_by, OLD.counted_by_name, OLD.reason_code))
      OR (recounted AND (NEW.counted_by_name IS NOT NULL OR NEW.reason_code IS NOT NULL))
      OR (NEW.recounts <> OLD.recounts AND NOT recounted)
      OR (NOT OLD.open AND NEW.open)
      OR (OLD.difference IS NOT NULL AND (NEW.difference, NEW.amount, NEW.material_document_id)
        IS DISTINCT FROM (OLD.difference, OLD.amount, OLD.material_document_id))
      OR (NEW.material_id, NEW.plant_id, NEW.storage_location_id, NEW.book_quantity, NEW.item_no, NEW.count_document_id)
        IS DISTINCT FROM (OLD.material_id, OLD.plant_id, OLD.storage_location_id, OLD.book_quantity, OLD.item_no, OLD.count_document_id) THEN
    RAISE EXCEPTION 'count_item_once: count document % item %: a count is entered once, taken off only by a recount that keeps it, and an item closed and posted once',
      OLD.count_document_id, OLD.item_no USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_once';
  END IF;
  RETURN NEW;
END $$;
