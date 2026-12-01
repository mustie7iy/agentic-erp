-- Reasons named or changed when a count's differences are posted (S2d4;
-- ADR-0082 As built S2d4, 03-data-model §3.35; SAP's reason for an
-- inventory difference entered with MI07, from memory): the posting
-- names an item's reason where its count named none and replaces the one
-- it named, while the document is counted and the item open and not yet
-- posted. It is not taken off, and once the difference is posted it is not
-- changed again. The application checks the reason against the
-- configuration and audits the change with the reason it replaced
-- (inventory.count_document.reason). Expand only (06 §6.4): the function
-- refuses less than 000518's, and nothing the previous version writes.
CREATE OR REPLACE FUNCTION inventory.count_item_once() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  recounted boolean := OLD.counted_quantity IS NOT NULL AND NEW.counted_quantity IS NULL AND OLD.open AND OLD.difference IS NULL
    AND NEW.recounts = OLD.recounts + 1
    AND EXISTS (SELECT FROM inventory.count_item_recount r WHERE r.tenant_id = OLD.tenant_id AND r.count_document_id = OLD.count_document_id
      AND r.item_no = OLD.item_no AND r.count_no = NEW.recounts);
  named boolean := false;
BEGIN
  -- A reason named at posting: on the open, counted item of a counted
  -- document whose difference is not posted, never taken off. Read only
  -- when the reason changes, not on every update of an item.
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
