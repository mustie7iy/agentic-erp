-- Counts of quality inspection and blocked stock (V356, product owner
-- 2026-12-02, released 2026-12-20; ADR-0082 As built V356; 03-data-model
-- §3.35; SAP's physical inventory item of a stock type, from memory): a
-- count document's item counts one stock type of its material (of a
-- batch-managed one, of a batch) at the document's location, its book
-- quantity that type's stock as the document was created, and its
-- difference posts into or out of that type. A material has one item per
-- batch and stock type in a document (count_item_material_once), and a
-- batch's stock type one open count at a location (count_item_one_open):
-- the posting block stays the material's at the location, whatever type
-- an open item counts. A recount document's item pairs with the first's of
-- the same batch and type (count_recount_paired). The type is fixed from
-- the insert on (no UPDATE grant). Expand only (06 §6.4): a column the
-- previous version never sets, its default what every item it writes
-- counts, keys that hold exactly as before for its rows, and a check NOT
-- VALID (000593 validates it).
ALTER TABLE inventory.count_item
  ADD COLUMN stock_type text NOT NULL DEFAULT 'unrestricted',
  ADD CONSTRAINT count_item_stock_type_check CHECK (stock_type IN ('unrestricted', 'quality_inspection', 'blocked')) NOT VALID;
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_material_once;
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_material_once
  UNIQUE NULLS NOT DISTINCT (tenant_id, count_document_id, material_id, batch_id, stock_type);
DROP INDEX inventory.count_item_one_open;
-- One open count of a material's batch (or of a material without batches)
-- in a stock type at a storage location; also what the posting block
-- looks a movement's location up by, its leading columns.
CREATE UNIQUE INDEX count_item_one_open ON inventory.count_item (tenant_id, material_id, plant_id, storage_location_id, batch_id, stock_type)
  NULLS NOT DISTINCT WHERE open;

-- 000572's pairing, by stock type too.
CREATE OR REPLACE FUNCTION inventory.count_recount_paired() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  first uuid;
BEGIN
  IF NEW.recount_document_id IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item r WHERE r.tenant_id = NEW.tenant_id
      AND r.count_document_id = NEW.recount_document_id AND r.material_id = NEW.material_id AND r.batch_id IS NOT DISTINCT FROM NEW.batch_id
      AND r.stock_type = NEW.stock_type AND r.book_quantity = NEW.book_quantity) THEN
    RAISE EXCEPTION 'count_recount_paired: count document % item % is handed to count document %, which does not count it', NEW.count_document_id,
      NEW.item_no, NEW.recount_document_id USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
  END IF;
  IF TG_OP = 'INSERT' AND NOT NEW.added THEN
    SELECT d.recount_of INTO first FROM inventory.count_document d WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.count_document_id;
    IF first IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item o WHERE o.tenant_id = NEW.tenant_id AND o.count_document_id = first
        AND o.material_id = NEW.material_id AND o.batch_id IS NOT DISTINCT FROM NEW.batch_id AND o.stock_type = NEW.stock_type
        AND o.book_quantity = NEW.book_quantity AND o.recount_document_id = NEW.count_document_id) THEN
      RAISE EXCEPTION 'count_recount_paired: count document % item % recounts no item of count document % handed to it', NEW.count_document_id,
        NEW.item_no, first USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
    END IF;
  END IF;
  RETURN NULL;
END $$;
