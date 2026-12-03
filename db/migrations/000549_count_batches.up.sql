-- Counts of batch-managed materials (V397, product owner 2026-12-02;
-- ADR-0082 As built S2c5; 03-data-model §3.35; SAP ISEG's CHARG, an item
-- per material and batch, from memory): a count document's item of a
-- batch-managed material counts one batch, its book quantity the batch's
-- unrestricted stock at the document's location as the document was
-- created. A batch the count finds there that the book does not hold is
-- an item the count adds (added), of book zero. A material has one item
-- per batch in a document (count_item_material_once), and a material's
-- batch one open count at a location (count_item_one_open): the posting
-- block stays the material's at the location, whatever batch an open item
-- counts. A recount document's item pairs with the first's of the same
-- batch (count_recount_paired); a line the recount document adds pairs
-- with none. The batch and whether the count added it are fixed from the
-- insert on (no UPDATE grant). Expand only (06 §6.4): columns the previous
-- version never sets (it writes no batch and adds no line), keys that
-- hold exactly as before for its rows (batch null), and a widened check
-- that refuses nothing it writes.
ALTER TABLE inventory.count_item
  ADD COLUMN batch_id uuid,
  ADD COLUMN added boolean NOT NULL DEFAULT false,
  -- A batch of the item's material.
  ADD CONSTRAINT count_item_batch_fkey FOREIGN KEY (tenant_id, batch_id, material_id) REFERENCES inventory.batch (tenant_id, id, material_id),
  -- A line the count added counts a batch the book did not hold there.
  ADD CONSTRAINT count_item_added_check CHECK (NOT added OR (batch_id IS NOT NULL AND book_quantity = 0));
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_material_once;
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_material_once UNIQUE NULLS NOT DISTINCT (tenant_id, count_document_id, material_id, batch_id);
DROP INDEX inventory.count_item_one_open;
-- One open count of a material's batch (or of a material without batches)
-- at a storage location; also what the posting block looks a movement's
-- location up by, its leading columns.
CREATE UNIQUE INDEX count_item_one_open ON inventory.count_item (tenant_id, material_id, plant_id, storage_location_id, batch_id) NULLS NOT DISTINCT
  WHERE open;

-- 000546's pairing, by batch too: an item handed to a recount document is
-- counted there, its material and batch from the same book quantity, and
-- an item a recount document is created with is an item of the first
-- handed to it; a line the recount document's count adds (added) is no
-- item of the first's.
CREATE OR REPLACE FUNCTION inventory.count_recount_paired() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  first uuid;
BEGIN
  IF NEW.recount_document_id IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item r WHERE r.tenant_id = NEW.tenant_id
      AND r.count_document_id = NEW.recount_document_id AND r.material_id = NEW.material_id AND r.batch_id IS NOT DISTINCT FROM NEW.batch_id
      AND r.book_quantity = NEW.book_quantity) THEN
    RAISE EXCEPTION 'count_recount_paired: count document % item % is handed to count document %, which does not count it', NEW.count_document_id,
      NEW.item_no, NEW.recount_document_id USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
  END IF;
  IF TG_OP = 'INSERT' AND NOT NEW.added THEN
    SELECT d.recount_of INTO first FROM inventory.count_document d WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.count_document_id;
    IF first IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.count_item o WHERE o.tenant_id = NEW.tenant_id AND o.count_document_id = first
        AND o.material_id = NEW.material_id AND o.batch_id IS NOT DISTINCT FROM NEW.batch_id AND o.book_quantity = NEW.book_quantity
        AND o.recount_document_id = NEW.count_document_id) THEN
      RAISE EXCEPTION 'count_recount_paired: count document % item % recounts no item of count document % handed to it', NEW.count_document_id,
        NEW.item_no, first USING ERRCODE = 'check_violation', CONSTRAINT = 'count_recount_paired';
    END IF;
  END IF;
  RETURN NULL;
END $$;
