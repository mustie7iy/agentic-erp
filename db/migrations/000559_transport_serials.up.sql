-- Serial numbers in stock transport orders (S2g3; ADR-0082 As built S2g3;
-- 03-data-model §3.35): a stock transport order's goods issue (351) of a
-- serial-managed material names the serial number of each unit, and its
-- line in transit carries them; an intercompany one's goods issue (643)
-- names them too. A unit so issued is in transit (inventory.serial's
-- in_transit): in no stock, at neither plant, until the goods receipt
-- takes it out of transit (the 101's line in transit, or the receiving
-- company's purchase order receipt line marked via_transit), and no other
-- movement moves it meanwhile: the unit is in transit by the goods issue
-- that put it there (transit_document_id), and only a receipt naming that
-- goods issue takes it out. The intercompany receipt's reversal (102)
-- puts it back in transit by the goods issue its receipt took it from.
-- Expand only (06 §6.4): columns with defaults the previous version never
-- sets (it puts no serial-managed material in transit and refuses one at
-- a stock transport order and a 643), and functions that do for every
-- movement the previous version writes what they did.

-- Whether a unit is in transit, then in no stock, and the material
-- document of the goods issue (351, 643) it is in transit by. No foreign
-- key: only movement_serial_moves writes it, from a document it is
-- posting or one a movement serial number names, and material documents
-- are insert-only.
ALTER TABLE inventory.serial ADD COLUMN in_transit boolean NOT NULL DEFAULT false,
  ADD COLUMN transit_document_id uuid,
  ADD CONSTRAINT serial_transit_in_no_stock CHECK (NOT in_transit OR plant_id IS NULL),
  ADD CONSTRAINT serial_transit_document CHECK (in_transit = (transit_document_id IS NOT NULL));

-- A serial number is written out of stock and out of transit; only its
-- movements move it.
CREATE OR REPLACE FUNCTION inventory.serial_out_of_stock() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.plant_id IS NOT NULL OR NEW.in_transit THEN
    RAISE EXCEPTION 'a serial number is written out of stock; its receipt puts it in stock' USING ERRCODE = 'check_violation',
      CONSTRAINT = 'serial_from_movements';
  END IF;
  RETURN NEW;
END $$;

-- Whether a line at a storage location moves the unit between stock and
-- transit: an intercompany order's goods issue (643) issues it into
-- transit, its purchase order goods receipt (101) receives it from
-- transit, and that receipt's reversal (102) issues it back into transit.
-- A line in transit moves its units into or out of transit by itself.
-- transit_document_id is the goods issue whose transit a line takes the
-- unit out of (a line in transit issuing it, or a receipt via transit),
-- or, on the intercompany receipt's reversal (102), puts it back into;
-- no other line names one.
ALTER TABLE inventory.movement_serial ADD COLUMN via_transit boolean NOT NULL DEFAULT false,
  ADD COLUMN transit_document_id uuid;

-- A serial number's movement moves it. A line at a storage location
-- receives the unit there, refused when it is in stock (so it is in stock
-- at most once) or in transit (so no other movement takes a unit in
-- transit), and issues it from there, refused unless it is in stock
-- there. A line in transit puts the unit in transit (a receipt there),
-- refused likewise, and takes it out of transit (an issue there), refused
-- unless it is in transit by the goods issue the line names. A line at a
-- storage location via transit receives the unit out of transit, refused
-- likewise, or issues it into transit, by its own document (643) or by
-- the goods issue it names (102). The movement is of its material, via
-- transit only a 643, 101 or 102 at a storage location, and a goods
-- issue is named exactly where it is used; a 102 names the one whose
-- transit the receipt it reverses took the unit out of, so the unit goes
-- back in transit by its own goods issue (and a receipt naming that one
-- alone takes it out again).
CREATE OR REPLACE FUNCTION inventory.movement_serial_moves() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  mv record;
  refused text;
  outof boolean;
BEGIN
  SELECT m.material_id, m.plant_id, m.storage_location_id, m.quantity, m.in_transit, d.legal_entity_id, d.movement_type, d.reversal_of_id INTO mv
  FROM inventory.movement m JOIN inventory.material_document d ON d.tenant_id = m.tenant_id AND d.id = m.material_document_id
  WHERE m.tenant_id = NEW.tenant_id AND m.material_document_id = NEW.material_document_id AND m.line_no = NEW.line_no;
  outof := (mv.quantity < 0 AND mv.in_transit) OR (mv.quantity > 0 AND NEW.via_transit);
  IF mv.material_id <> NEW.material_id OR (NEW.via_transit AND (mv.in_transit OR mv.movement_type NOT IN ('643', '101', '102')))
     OR (NEW.transit_document_id IS NOT NULL) <> (outof OR (NEW.via_transit AND mv.quantity < 0 AND mv.movement_type = '102'))
     OR (NEW.via_transit AND mv.quantity < 0 AND mv.movement_type = '102' AND NOT EXISTS (
       SELECT FROM inventory.movement_serial r
       WHERE r.tenant_id = NEW.tenant_id AND r.material_document_id = mv.reversal_of_id AND r.serial_id = NEW.serial_id AND r.via_transit
         AND r.transit_document_id = NEW.transit_document_id)) THEN
    RAISE EXCEPTION 'a serial number is moved by a movement of its material, via transit only by a 643, 101 or 102 at a storage location, naming the goods issue whose transit it leaves or, reversed, reenters'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'movement_serial_of_movement';
  END IF;
  IF mv.quantity > 0 AND NOT NEW.via_transit THEN
    -- Received at the location, or put in transit by a line in transit.
    UPDATE inventory.serial SET plant_id = CASE WHEN mv.in_transit THEN NULL ELSE mv.plant_id END,
      storage_location_id = CASE WHEN mv.in_transit THEN NULL ELSE mv.storage_location_id END, in_transit = mv.in_transit,
      transit_document_id = CASE WHEN mv.in_transit THEN NEW.material_document_id END, legal_entity_id = mv.legal_entity_id, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND plant_id IS NULL AND NOT in_transit;
    refused := 'serial_in_stock_once';
  ELSIF outof THEN
    -- Received out of transit via transit, or taken out of transit by a
    -- line in transit, from the transit of the goods issue it names.
    UPDATE inventory.serial SET plant_id = CASE WHEN mv.in_transit THEN NULL ELSE mv.plant_id END,
      storage_location_id = CASE WHEN mv.in_transit THEN NULL ELSE mv.storage_location_id END, in_transit = false, transit_document_id = NULL,
      legal_entity_id = mv.legal_entity_id, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND in_transit AND transit_document_id = NEW.transit_document_id;
    refused := 'serial_from_transit';
  ELSE
    -- Issued from the location, into transit via transit: by the 643
    -- itself, or by the goods issue a reversed receipt names (102).
    UPDATE inventory.serial SET plant_id = NULL, storage_location_id = NULL, in_transit = NEW.via_transit,
      transit_document_id = CASE WHEN NEW.via_transit THEN coalesce(NEW.transit_document_id, NEW.material_document_id) END,
      legal_entity_id = mv.legal_entity_id, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND plant_id = mv.plant_id AND storage_location_id = mv.storage_location_id;
    refused := 'serial_issued_from_stock';
  END IF;
  IF FOUND THEN
    RETURN NULL;
  END IF;
  IF refused = 'serial_in_stock_once' AND EXISTS (SELECT FROM inventory.serial WHERE tenant_id = NEW.tenant_id AND id = NEW.serial_id AND in_transit) THEN
    refused := 'serial_held_in_transit';
  END IF;
  RAISE EXCEPTION '%', CASE refused
      WHEN 'serial_in_stock_once' THEN 'a serial number is received when it is in no stock: it is in stock at most once'
      WHEN 'serial_held_in_transit' THEN 'a serial number in transit is moved only by the receipt that takes it out of transit'
      WHEN 'serial_from_transit' THEN 'a serial number is taken out of transit when it is in transit by the goods issue named'
      ELSE 'a serial number is issued from the location it is in stock at' END
    USING ERRCODE = 'check_violation', CONSTRAINT = refused;
END $$;

-- At commit, a movement of a serial-managed stock row, at a location or
-- in transit, names as many serial numbers as its quantity is units, and
-- any other movement none.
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
  IF (managed AND named <> abs(mv.quantity)) OR (NOT managed AND named <> 0) THEN
    RAISE EXCEPTION 'a movement of a serial-managed material names a serial number for each unit it moves, and no other movement names one'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'movement_serials';
  END IF;
END $$;
