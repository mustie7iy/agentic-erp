-- Recount documents, which the previous version cannot hold, are refused
-- rather than dropped (06 §6.4: a down migration loses no data). An item
-- handed to a recount document names one that names its document as the
-- first (count_item_once), so none means no item was handed over either.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.count_document WHERE recount_of IS NOT NULL) THEN
    RAISE EXCEPTION 'recount documents linked to a first count document exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER count_recount_paired ON inventory.count_item;
DROP FUNCTION inventory.count_recount_paired();
-- 000533's count_item_once.
CREATE OR REPLACE FUNCTION inventory.count_item_once() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  recounted boolean := OLD.counted_quantity IS NOT NULL AND NEW.counted_quantity IS NULL AND OLD.open AND OLD.difference IS NULL
    AND NEW.recounts = OLD.recounts + 1
    AND EXISTS (SELECT FROM inventory.count_item_recount r WHERE r.tenant_id = OLD.tenant_id AND r.count_document_id = OLD.count_document_id
      AND r.item_no = OLD.item_no AND r.count_no = NEW.recounts);
  named boolean := false;
BEGIN
  IF NEW.reason_code IS DISTINCT FROM OLD.reason_code THEN
    named := OLD.counted_quantity IS NOT NULL AND OLD.open AND NEW.open AND OLD.difference IS NULL AND NEW.reason_code IS NOT NULL
      AND EXISTS (SELECT FROM inventory.count_document d WHERE d.tenant_id = OLD.tenant_id AND d.id = OLD.count_document_id AND d.status = 'counted');
  END IF;
  IF (OLD.counted_quantity IS NOT NULL AND NOT recounted AND (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at,
        NEW.counted_by, NEW.counted_by_name) IS DISTINCT FROM (OLD.counted_quantity, OLD.entry_quantity, OLD.entry_uom_code,
        OLD.counted_at, OLD.counted_by, OLD.counted_by_name))
      OR (OLD.counted_quantity IS NOT NULL AND NOT recounted AND NEW.reason_code IS DISTINCT FROM OLD.reason_code AND NOT named)
      OR (recounted AND (NEW.counted_by_name IS NOT NULL OR NEW.reason_code IS NOT NULL))
      OR (NEW.recounts <> OLD.recounts AND NOT recounted)
      OR (NOT OLD.open AND NEW.open)
      OR (OLD.difference IS NOT NULL AND (NEW.difference, NEW.amount, NEW.material_document_id)
        IS DISTINCT FROM (OLD.difference, OLD.amount, OLD.material_document_id))
      OR (NEW.material_id, NEW.plant_id, NEW.storage_location_id, NEW.book_quantity, NEW.item_no, NEW.count_document_id)
        IS DISTINCT FROM (OLD.material_id, OLD.plant_id, OLD.storage_location_id, OLD.book_quantity, OLD.item_no, OLD.count_document_id) THEN
    RAISE EXCEPTION 'count_item_once: count document % item %: a count is entered once, its reason named or changed only before its difference is posted, taken off only by a recount that keeps it, and an item closed and posted once',
      OLD.count_document_id, OLD.item_no USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_once';
  END IF;
  RETURN NEW;
END $$;
REVOKE UPDATE (recount_document_id) ON inventory.count_item FROM erp_app;
ALTER TABLE inventory.count_item DROP COLUMN recount_document_id;
ALTER TABLE inventory.count_document DROP COLUMN recount_of;
