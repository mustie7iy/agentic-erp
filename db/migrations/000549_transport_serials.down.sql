-- The guard below reads every tenant's rows: a role held to row-level
-- security fails here, rather than finds no row and drops what exists
-- (06 §6.4).
SET LOCAL row_security = off;
-- A serial number moved in transit, which the previous version cannot
-- hold, is refused rather than dropped (06 §6.4: a down migration loses
-- no data).
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.movement_serial WHERE via_transit)
     OR EXISTS (SELECT FROM inventory.movement_serial ms JOIN inventory.movement m ON m.tenant_id = ms.tenant_id
       AND m.material_document_id = ms.material_document_id AND m.line_no = ms.line_no WHERE m.in_transit) THEN
    RAISE EXCEPTION 'serial numbers have moved in transit; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- check_movement_serials, movement_serial_moves and serial_out_of_stock
-- as 000435 left them.
CREATE OR REPLACE FUNCTION inventory.check_movement_serials(tenant uuid, document uuid, line smallint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  mv record;
  managed boolean;
  named bigint;
BEGIN
  SELECT material_id, plant_id, storage_location_id, quantity, in_transit INTO mv FROM inventory.movement
  WHERE tenant_id = tenant AND material_document_id = document AND line_no = line;
  IF mv.in_transit THEN
    SELECT serial_managed INTO managed FROM inventory.transit_stock
    WHERE tenant_id = tenant AND material_id = mv.material_id AND plant_id = mv.plant_id AND storage_location_id = mv.storage_location_id;
  ELSE
    SELECT serial_managed INTO managed FROM inventory.stock
    WHERE tenant_id = tenant AND material_id = mv.material_id AND plant_id = mv.plant_id AND storage_location_id = mv.storage_location_id;
  END IF;
  SELECT count(*) INTO named FROM inventory.movement_serial
  WHERE tenant_id = tenant AND material_document_id = document AND line_no = line;
  IF (managed AND (mv.in_transit OR named <> abs(mv.quantity))) OR (NOT managed AND named <> 0) THEN
    RAISE EXCEPTION 'a movement of a serial-managed material names a serial number for each unit it moves, and no other movement names one'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'movement_serials';
  END IF;
END $$;
CREATE OR REPLACE FUNCTION inventory.movement_serial_moves() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  mv record;
BEGIN
  SELECT m.material_id, m.plant_id, m.storage_location_id, m.quantity, m.in_transit, d.legal_entity_id INTO mv
  FROM inventory.movement m JOIN inventory.material_document d ON d.tenant_id = m.tenant_id AND d.id = m.material_document_id
  WHERE m.tenant_id = NEW.tenant_id AND m.material_document_id = NEW.material_document_id AND m.line_no = NEW.line_no;
  IF mv.material_id <> NEW.material_id OR mv.in_transit THEN
    RAISE EXCEPTION 'a serial number is moved by a movement of its material at a storage location' USING ERRCODE = 'check_violation',
      CONSTRAINT = 'movement_serial_of_movement';
  END IF;
  IF mv.quantity > 0 THEN
    UPDATE inventory.serial SET plant_id = mv.plant_id, storage_location_id = mv.storage_location_id, legal_entity_id = mv.legal_entity_id,
      updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND plant_id IS NULL;
    IF NOT FOUND THEN
      RAISE EXCEPTION 'a serial number is received when it is in no stock: it is in stock at most once' USING ERRCODE = 'check_violation',
        CONSTRAINT = 'serial_in_stock_once';
    END IF;
  ELSE
    UPDATE inventory.serial SET plant_id = NULL, storage_location_id = NULL, legal_entity_id = mv.legal_entity_id, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND plant_id = mv.plant_id AND storage_location_id = mv.storage_location_id;
    IF NOT FOUND THEN
      RAISE EXCEPTION 'a serial number is issued from the location it is in stock at' USING ERRCODE = 'check_violation',
        CONSTRAINT = 'serial_issued_from_stock';
    END IF;
  END IF;
  RETURN NULL;
END $$;
ALTER TABLE inventory.movement_serial DROP COLUMN via_transit, DROP COLUMN transit_document_id;
CREATE OR REPLACE FUNCTION inventory.serial_out_of_stock() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.plant_id IS NOT NULL THEN
    RAISE EXCEPTION 'a serial number is written out of stock; its receipt puts it in stock' USING ERRCODE = 'check_violation',
      CONSTRAINT = 'serial_from_movements';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE inventory.serial DROP COLUMN in_transit, DROP COLUMN transit_document_id;
