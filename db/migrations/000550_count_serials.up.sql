-- Counts of serial-numbered materials (V412, product owner 2026-12-02;
-- ADR-0082 As built S2c6; 03-data-model §3.35; SAP MI04's serial numbers
-- of a count item, from memory): a count document's item of a
-- serial-managed material lists the units its book held at the location
-- as the document was created (book), each serial number once in a
-- document, and the units its latest count found (found, null until the
-- item is counted): a unit the book holds found or not, and a unit found
-- that the book does not hold there. Posting moves each unit not found
-- out of stock and each unit found besides the book into it, naming the
-- material document that moved it. A unit is of the item's material.
-- The application changes only found and the material document; nothing
-- is deleted. An item whose count exchanged units with its quantity
-- matching posts both ways and names a reason (count_item_reason_check,
-- widened: a reason on a count equal to its book is refused at commit
-- unless the item's units moved). Expand only (06 §6.4): a new table the
-- previous version never writes, and a check widened for rows it never
-- writes.
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_of_material UNIQUE (tenant_id, count_document_id, item_no, material_id);
CREATE TABLE inventory.count_serial (
  tenant_id             uuid NOT NULL,
  count_document_id     uuid NOT NULL,
  item_no               smallint NOT NULL,
  serial_id             uuid NOT NULL,
  material_id           uuid NOT NULL,     -- materials context: the item's
  book                  boolean NOT NULL,  -- in stock at the location as the document was created
  found                 boolean,           -- found by the item's latest count; null until it is counted
  material_document_id  uuid,              -- the count's 701 or 702 that moved the unit, once posted
  PRIMARY KEY (tenant_id, count_document_id, serial_id),
  CONSTRAINT count_serial_item_fkey FOREIGN KEY (tenant_id, count_document_id, item_no, material_id)
    REFERENCES inventory.count_item (tenant_id, count_document_id, item_no, material_id),
  CONSTRAINT count_serial_serial_fkey FOREIGN KEY (tenant_id, serial_id, material_id) REFERENCES inventory.serial (tenant_id, id, material_id),
  CONSTRAINT count_serial_material_document_fkey FOREIGN KEY (tenant_id, material_document_id)
    REFERENCES inventory.material_document (tenant_id, id),
  -- A unit the book did not hold is listed because a count found it.
  CONSTRAINT count_serial_found_check CHECK (book OR found IS NOT NULL),
  -- Only a unit whose count differs from its book moves.
  CONSTRAINT count_serial_moved_check CHECK (material_document_id IS NULL OR (found IS NOT NULL AND found <> book))
);
-- A serial number's counts.
CREATE INDEX count_serial_by_serial ON inventory.count_serial (tenant_id, serial_id);
SELECT platform.secure_table('inventory.count_serial'::regclass);
GRANT UPDATE (found, material_document_id) ON inventory.count_serial TO erp_app;

ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_reason_check;
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_reason_check CHECK (reason_code IS NULL OR counted_quantity IS NOT NULL);
-- 000518's rule that a count equal to its book names no reason, but for an
-- item whose units the count exchanged: checked at commit, as the units
-- are written after the count. The trigger names no column, so 000518's
-- down still drops reason_code (TestDownsRevert).
CREATE FUNCTION inventory.count_item_reason_exchange() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.reason_code IS NOT NULL AND NEW.counted_quantity = NEW.book_quantity AND NOT EXISTS (SELECT FROM inventory.count_serial s
      WHERE s.tenant_id = NEW.tenant_id AND s.count_document_id = NEW.count_document_id AND s.item_no = NEW.item_no AND s.found <> s.book) THEN
    RAISE EXCEPTION 'count_item_reason_check: count document % item % names a reason with no difference', NEW.count_document_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'count_item_reason_check';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER count_item_reason_exchange AFTER INSERT OR UPDATE ON inventory.count_item
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION inventory.count_item_reason_exchange();
