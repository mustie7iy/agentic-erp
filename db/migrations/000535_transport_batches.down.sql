-- The guard below reads every tenant's rows: a role held to row-level
-- security fails here, rather than finds no row and drops what exists
-- (06 §6.4).
SET LOCAL row_security = off;
-- A batch moved in transit, which the previous version cannot hold, is
-- refused rather than dropped (06 §6.4: a down migration loses no data).
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.movement WHERE in_transit AND batch_id IS NOT NULL) THEN
    RAISE EXCEPTION 'batches have moved in transit; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- movement_stock as 000513 left it.
CREATE OR REPLACE FUNCTION inventory.movement_stock() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  managed boolean;
  free numeric := CASE WHEN NEW.stock_type = 'unrestricted' THEN NEW.quantity ELSE 0 END;
  inspected numeric := CASE WHEN NEW.stock_type = 'quality_inspection' THEN NEW.quantity ELSE 0 END;
  held numeric := CASE WHEN NEW.stock_type = 'blocked' THEN NEW.quantity ELSE 0 END;
BEGIN
  IF NEW.in_transit THEN
    UPDATE inventory.transit_stock SET quantity = quantity + NEW.quantity, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
    RETURNING batch_managed INTO managed;
  ELSE
    UPDATE inventory.stock SET quantity = quantity + free, quality_inspection = quality_inspection + inspected, blocked = blocked + held,
      updated_at = now()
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
    UPDATE inventory.batch_stock SET quantity = quantity + free, quality_inspection = quality_inspection + inspected, blocked = blocked + held,
      updated_at = now()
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
ALTER TABLE inventory.movement ADD CONSTRAINT movement_batch_not_in_transit CHECK (batch_id IS NULL OR NOT in_transit);
DROP TABLE inventory.transit_batch_stock;
