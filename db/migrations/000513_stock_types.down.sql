-- Stock in quality inspection or blocked, and the transfer postings
-- between stock types, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.movement WHERE stock_type <> 'unrestricted')
     OR EXISTS (SELECT FROM inventory.material_document WHERE movement_type IN ('321', '322', '343', '344', '349', '350')) THEN
    RAISE EXCEPTION 'stock in quality inspection or blocked, or transfers between stock types, exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- The checks go back to 000505's state, validated.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '311', '312', '301', '302', '601', '602',
                             '643', '653', '701', '702')),
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK ((reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '312', '302', '602')));
-- material_document_reversal as 000376 has it.
CREATE OR REPLACE FUNCTION inventory.material_document_reversal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.reversal_of_id IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.material_document o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.reversal_of_id AND o.legal_entity_id = NEW.legal_entity_id
        AND NEW.movement_type = (o.movement_type::integer + 1)::text AND o.reversal_of_id IS NULL) THEN
    RAISE EXCEPTION 'a reversal is of its original''s company, with its movement type''s reversal'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'material_document_reversal';
  END IF;
  RETURN NEW;
END $$;
-- movement_stock as 000428 has it.
CREATE OR REPLACE FUNCTION inventory.movement_stock() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  managed boolean;
BEGIN
  IF NEW.in_transit THEN
    UPDATE inventory.transit_stock SET quantity = quantity + NEW.quantity, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
    RETURNING batch_managed INTO managed;
  ELSE
    UPDATE inventory.stock SET quantity = quantity + NEW.quantity, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
    RETURNING batch_managed INTO managed;
  END IF;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'a movement adds to a stock row written before it' USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'movement_stock';
  END IF;
  IF managed <> (NEW.batch_id IS NOT NULL) OR (managed AND NEW.in_transit) THEN
    RAISE EXCEPTION 'a movement of a batch-managed material at a storage location names its batch, and no other movement names one'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'movement_batch';
  END IF;
  IF NEW.batch_id IS NOT NULL THEN
    UPDATE inventory.batch_stock SET quantity = quantity + NEW.quantity, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
      AND batch_id = NEW.batch_id;
    IF NOT FOUND THEN
      RAISE EXCEPTION 'a movement of a batch adds to a batch stock row written before it' USING ERRCODE = 'foreign_key_violation',
        CONSTRAINT = 'movement_batch_stock';
    END IF;
  END IF;
  UPDATE inventory.valuation SET quantity = quantity + NEW.quantity, value = value + NEW.amount, version = version + 1,
    price = CASE WHEN price_control = 'moving_average' AND quantity + NEW.quantity > 0
      THEN div(2 * (value::numeric + NEW.amount) * price_unit + (quantity + NEW.quantity), 2 * (quantity + NEW.quantity))::bigint ELSE price END
  WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'a movement is valued by its material''s valuation in the plant' USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'movement_valuation';
  END IF;
  RETURN NULL;
END $$;
DROP TRIGGER batch_stock_types_from_movements ON inventory.batch_stock;
DROP TRIGGER stock_types_from_movements ON inventory.stock;
DROP FUNCTION inventory.stock_types_empty();
ALTER TABLE inventory.batch_stock DROP COLUMN blocked, DROP COLUMN quality_inspection;
ALTER TABLE inventory.stock DROP COLUMN blocked, DROP COLUMN quality_inspection;
ALTER TABLE inventory.movement DROP CONSTRAINT movement_stock_type_in_transit, DROP COLUMN stock_type;
