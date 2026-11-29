-- Stock types (S1c3; ADR-0082 As built S1c3; 03-data-model §3.35): the
-- stock of a material at a storage location of a plant, and of a batch
-- there, is held as unrestricted-use stock (the quantity it always held),
-- stock in quality inspection and blocked stock (SAP MARD's and MCHB's
-- LABST, INSME and SPEME, from memory). Each movement line moves one
-- stock type (stock_type), unrestricted on every line but those of a
-- transfer posting between stock types, which a person posts as its own
-- movement type: 321 quality inspection to unrestricted and 322 back, 343
-- blocked to unrestricted and 344 back, 349 blocked to quality inspection
-- and 350 back (SAP's numbers, from memory). Each of a pair reverses the
-- other: a 322 reverses a 321 and a 321 a 322 posted on its own, as SAP's
-- reversal movement types are posted directly too (from memory). Only the
-- unrestricted quantity (quantity) is available; the valuation counts
-- every type, so a transfer between types leaves its quantity and value
-- as they were. A line in transit is unrestricted stock (transit_stock
-- has no types). Expand only (06 §6.4): columns with a default the
-- previous version never sets (every line it writes is unrestricted, and
-- its stock rows hold no other type), the checks widened NOT VALID
-- (validated by 000514), which the previous version, writing none of the
-- six types, always passes, a movement_stock that does for every movement
-- the previous version writes what it did, and a reversal trigger that
-- pairs every type the previous version writes as before.

ALTER TABLE inventory.movement
  ADD COLUMN stock_type text NOT NULL DEFAULT 'unrestricted'
    CONSTRAINT movement_stock_type_check CHECK (stock_type IN ('unrestricted', 'quality_inspection', 'blocked')),
  ADD CONSTRAINT movement_stock_type_in_transit CHECK (stock_type = 'unrestricted' OR NOT in_transit);

-- A location's and a batch's stock in quality inspection and blocked,
-- never below zero, written empty and changed only by movements, as their
-- unrestricted quantity is.
ALTER TABLE inventory.stock
  ADD COLUMN quality_inspection numeric(20,6) NOT NULL DEFAULT 0
    CONSTRAINT stock_quality_inspection_not_negative CHECK (quality_inspection >= 0),
  ADD COLUMN blocked numeric(20,6) NOT NULL DEFAULT 0 CONSTRAINT stock_blocked_not_negative CHECK (blocked >= 0);
ALTER TABLE inventory.batch_stock
  ADD COLUMN quality_inspection numeric(20,6) NOT NULL DEFAULT 0
    CONSTRAINT batch_stock_quality_inspection_not_negative CHECK (quality_inspection >= 0),
  ADD COLUMN blocked numeric(20,6) NOT NULL DEFAULT 0 CONSTRAINT batch_stock_blocked_not_negative CHECK (blocked >= 0);
CREATE FUNCTION inventory.stock_types_empty() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.quality_inspection <> 0 OR NEW.blocked <> 0 THEN
    RAISE EXCEPTION 'a stock row starts with nothing in quality inspection or blocked; movements add to it'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'stock_types_from_movements';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION inventory.stock_types_empty() OWNER TO erp_owner;
CREATE TRIGGER stock_types_from_movements BEFORE INSERT ON inventory.stock FOR EACH ROW EXECUTE FUNCTION inventory.stock_types_empty();
CREATE TRIGGER batch_stock_types_from_movements BEFORE INSERT ON inventory.batch_stock FOR EACH ROW EXECUTE FUNCTION inventory.stock_types_empty();

-- A movement adds its quantity to its stock row's column of its stock
-- type, or to its transit stock row when it is in transit, and to its
-- batch's likewise, as 000428 has it otherwise; its quantity and value go
-- to its material's valuation in the plant whatever its type.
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

-- The six transfer postings between stock types, each reversed by the
-- other of its pair and posted on its own too; no reference.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '311', '312', '301', '302', '601', '602',
                             '643', '653', '701', '702', '321', '322', '343', '344', '349', '350')) NOT VALID,
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK (movement_type IN ('321', '322', '343', '344', '349', '350')
      OR (reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '312', '302', '602'))) NOT VALID;
-- A reversal is of its original's company, with its movement type's
-- reversal: the type after it (501 by 502 and so on, as 000376 has it),
-- and the other of a stock type pair (321 and 322, 343 and 344, 349 and
-- 350) either way.
CREATE OR REPLACE FUNCTION inventory.material_document_reversal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.reversal_of_id IS NOT NULL AND NOT EXISTS (SELECT FROM inventory.material_document o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.reversal_of_id AND o.legal_entity_id = NEW.legal_entity_id
        AND NEW.movement_type = (CASE WHEN o.movement_type IN ('322', '344', '350') THEN o.movement_type::integer - 1
          ELSE o.movement_type::integer + 1 END)::text
        AND o.reversal_of_id IS NULL) THEN
    RAISE EXCEPTION 'a reversal is of its original''s company, with its movement type''s reversal'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'material_document_reversal';
  END IF;
  RETURN NEW;
END $$;
