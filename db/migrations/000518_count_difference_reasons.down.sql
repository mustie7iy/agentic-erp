-- Counts and earlier counts naming a reason, which the previous version
-- cannot hold, are refused rather than dropped (06 §6.4: a down migration
-- loses no data). An earlier count is its item's count as it was
-- (count_item_recount_check), so each is checked on its own.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.count_item WHERE reason_code IS NOT NULL)
      OR EXISTS (SELECT FROM inventory.count_item_recount WHERE reason_code IS NOT NULL) THEN
    RAISE EXCEPTION 'counts naming a reason for their difference exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000490's count_item_recount_check and count_item_once.
CREATE OR REPLACE FUNCTION inventory.count_item_recount_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM inventory.count_item i WHERE i.tenant_id = NEW.tenant_id AND i.count_document_id = NEW.count_document_id
      AND i.item_no = NEW.item_no AND i.open AND i.difference IS NULL AND i.recounts + 1 = NEW.count_no
      AND (i.counted_quantity, i.entry_quantity, i.entry_uom_code, i.counted_at, i.counted_by, i.counted_by_name)
        IS NOT DISTINCT FROM (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at, NEW.counted_by, NEW.counted_by_name)) THEN
    RAISE EXCEPTION 'count_item_recount_check: count document % item %: count % is not the open item''s count', NEW.count_document_id, NEW.item_no,
      NEW.count_no USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_recount_check';
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION inventory.count_item_once() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  -- The count's name goes with it: taken off with it, set with it.
  recounted boolean := OLD.counted_quantity IS NOT NULL AND NEW.counted_quantity IS NULL AND OLD.open AND OLD.difference IS NULL
    AND NEW.recounts = OLD.recounts + 1
    AND EXISTS (SELECT FROM inventory.count_item_recount r WHERE r.tenant_id = OLD.tenant_id AND r.count_document_id = OLD.count_document_id
      AND r.item_no = OLD.item_no AND r.count_no = NEW.recounts);
BEGIN
  IF (OLD.counted_quantity IS NOT NULL AND NOT recounted AND (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at,
        NEW.counted_by, NEW.counted_by_name) IS DISTINCT FROM (OLD.counted_quantity, OLD.entry_quantity, OLD.entry_uom_code, OLD.counted_at,
        OLD.counted_by, OLD.counted_by_name))
      OR (recounted AND NEW.counted_by_name IS NOT NULL)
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
ALTER TABLE inventory.count_item_recount DROP COLUMN reason_code;
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_reason_check, DROP COLUMN reason_code;
