-- A recount by a new document linked to the first (S2d5; ADR-0082 As
-- built S2d5; 03-data-model §3.35; SAP MI11's recount document and its
-- reference to the original, from memory): counted items of a count
-- document whose differences are not posted are handed to a new count
-- document of the same storage location, which names the first
-- (recount_of) and counts their materials again from the same frozen book
-- quantities. On the first, each item handed over is closed and names the
-- recount document (recount_document_id); it is never posted or
-- recounted there, and its outcome is the recount document's. The posting
-- block passes from the first's item to the recount's in one transaction,
-- so no movement falls between them. Expand only (06 §6.4): two columns the
-- previous version neither reads nor writes, a check and a widened
-- count_item_once that refuse nothing it writes, and a deferred check that
-- only items naming a link meet.
ALTER TABLE inventory.count_document
  ADD COLUMN recount_of uuid,
  -- The first document, of the same plant and storage location: the
  -- recount counts what it counted, where it counted it.
  ADD CONSTRAINT count_document_recount_of_fkey FOREIGN KEY (tenant_id, recount_of, plant_id, storage_location_id)
    REFERENCES inventory.count_document (tenant_id, id, plant_id, storage_location_id),
  ADD CONSTRAINT count_document_recount_of_check CHECK (recount_of <> id);
-- No UPDATE grant: a document is a recount of the first from its insert on.

ALTER TABLE inventory.count_item
  ADD COLUMN recount_document_id uuid,
  ADD CONSTRAINT count_item_recount_document_fkey FOREIGN KEY (tenant_id, recount_document_id) REFERENCES inventory.count_document (tenant_id, id),
  -- An item handed to a recount document was counted, is closed and posts
  -- nothing on its own document.
  ADD CONSTRAINT count_item_recount_document_check CHECK (recount_document_id IS NULL
    OR (counted_quantity IS NOT NULL AND NOT open AND difference IS NULL));
GRANT UPDATE (recount_document_id) ON inventory.count_item TO erp_app;

-- 000533's count_item_once, and: an item is handed to a recount document
-- once, never back, and only while it is open, counted and not posted on a
-- counting or counted document, closing as it is handed over, to a
-- counting document that names its document as the first.
CREATE OR REPLACE FUNCTION inventory.count_item_once() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  recounted boolean := OLD.counted_quantity IS NOT NULL AND NEW.counted_quantity IS NULL AND OLD.open AND OLD.difference IS NULL
    AND NEW.recounts = OLD.recounts + 1
    AND EXISTS (SELECT FROM inventory.count_item_recount r WHERE r.tenant_id = OLD.tenant_id AND r.count_document_id = OLD.count_document_id
      AND r.item_no = OLD.item_no AND r.count_no = NEW.recounts);
  named boolean := false;
  handed boolean := false;
BEGIN
  -- A reason named at posting: on the open, counted item of a counted
  -- document whose difference is not posted, never taken off. Read only
  -- when the reason changes, not on every update of an item.
  IF NEW.reason_code IS DISTINCT FROM OLD.reason_code THEN
    named := OLD.counted_quantity IS NOT NULL AND OLD.open AND NEW.open AND OLD.difference IS NULL AND NEW.reason_code IS NOT NULL
      AND EXISTS (SELECT FROM inventory.count_document d WHERE d.tenant_id = OLD.tenant_id AND d.id = OLD.count_document_id AND d.status = 'counted');
  END IF;
  -- Handed to a recount document (S2d5). Read only when the link changes.
  IF NEW.recount_document_id IS DISTINCT FROM OLD.recount_document_id THEN
    handed := OLD.recount_document_id IS NULL AND OLD.counted_quantity IS NOT NULL AND OLD.open AND NOT NEW.open AND OLD.difference IS NULL
      AND EXISTS (SELECT FROM inventory.count_document d WHERE d.tenant_id = OLD.tenant_id AND d.id = OLD.count_document_id
        AND d.status IN ('counting', 'counted'))
      AND EXISTS (SELECT FROM inventory.count_document r WHERE r.tenant_id = OLD.tenant_id AND r.id = NEW.recount_document_id
        AND r.recount_of = OLD.count_document_id AND r.status = 'counting');
  END IF;
  IF (OLD.counted_quantity IS NOT NULL AND NOT recounted AND (NEW.counted_quantity, NEW.entry_quantity, NEW.entry_uom_code, NEW.counted_at,
        NEW.counted_by, NEW.counted_by_name) IS DISTINCT FROM (OLD.counted_quantity, OLD.entry_quantity, OLD.entry_uom_code,
        OLD.counted_at, OLD.counted_by, OLD.counted_by_name))
      OR (OLD.counted_quantity IS NOT NULL AND NOT recounted AND NEW.reason_code IS DISTINCT FROM OLD.reason_code AND NOT named)
      OR (recounted AND (NEW.counted_by_name IS NOT NULL OR NEW.reason_code IS NOT NULL))
      OR (NEW.recounts <> OLD.recounts AND NOT recounted)
      OR (NOT OLD.open AND NEW.open)
      OR (NEW.recount_document_id IS DISTINCT FROM OLD.recount_document_id AND NOT handed)
      OR (OLD.difference IS NOT NULL AND (NEW.difference, NEW.amount, NEW.material_document_id)
        IS DISTINCT FROM (OLD.difference, OLD.amount, OLD.material_document_id))
      OR (NEW.material_id, NEW.plant_id, NEW.storage_location_id, NEW.book_quantity, NEW.item_no, NEW.count_document_id)
        IS DISTINCT FROM (OLD.material_id, OLD.plant_id, OLD.storage_location_id, OLD.book_quantity, OLD.item_no, OLD.count_document_id) THEN
    RAISE EXCEPTION 'count_item_once: count document % item %: a count is entered once, its reason named or changed only before its difference is posted, taken off only by a recount that keeps it, handed to a recount document once while open, and an item closed and posted once',
      OLD.count_document_id, OLD.item_no USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_once';
  END IF;
  RETURN NEW;
END $$;

-- The two documents pair item by item (S2d5): an item handed to a recount
-- document is counted there, its material from the same book quantity, and
-- an item of a recount document is an item of the first handed to it, of
-- the same material and book. Checked at commit, as the application writes
-- the pair: the first's item closes before the recount's opens, which the
-- one open count of a material at a location (count_item_one_open) asks.
CREATE FUNCTION inventory.count_recount_paired() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  first uuid;
BEGIN
  IF NEW.recount_document_id IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item r WHERE r.tenant_id = NEW.tenant_id
      AND r.count_document_id = NEW.recount_document_id AND r.material_id = NEW.material_id AND r.book_quantity = NEW.book_quantity) THEN
    RAISE EXCEPTION 'count_recount_paired: count document % item % is handed to count document %, which does not count it', NEW.count_document_id,
      NEW.item_no, NEW.recount_document_id USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
  END IF;
  IF TG_OP = 'INSERT' THEN
    SELECT d.recount_of INTO first FROM inventory.count_document d WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.count_document_id;
    IF first IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item o WHERE o.tenant_id = NEW.tenant_id AND o.count_document_id = first
        AND o.material_id = NEW.material_id AND o.book_quantity = NEW.book_quantity AND o.recount_document_id = NEW.count_document_id) THEN
      RAISE EXCEPTION 'count_recount_paired: count document % item % recounts no item of count document % handed to it', NEW.count_document_id,
        NEW.item_no, first USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
    END IF;
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER count_recount_paired AFTER INSERT OR UPDATE OF recount_document_id ON inventory.count_item
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION inventory.count_recount_paired();
