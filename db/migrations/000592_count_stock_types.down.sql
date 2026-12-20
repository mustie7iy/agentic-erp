-- Count items of quality inspection or blocked stock, which the previous
-- version cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.count_item WHERE stock_type <> 'unrestricted') THEN
    RAISE EXCEPTION 'count items of quality inspection or blocked stock exist; 000592 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000572's pairing.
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
DROP INDEX inventory.count_item_one_open;
CREATE UNIQUE INDEX count_item_one_open ON inventory.count_item (tenant_id, material_id, plant_id, storage_location_id, batch_id) NULLS NOT DISTINCT
  WHERE open;
ALTER TABLE inventory.count_item DROP CONSTRAINT count_item_material_once;
ALTER TABLE inventory.count_item ADD CONSTRAINT count_item_material_once UNIQUE NULLS NOT DISTINCT (tenant_id, count_document_id, material_id, batch_id);
ALTER TABLE inventory.count_item DROP COLUMN stock_type;
