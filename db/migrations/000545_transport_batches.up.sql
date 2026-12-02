-- Batches in stock transport orders (S2f4; ADR-0082 As built S2f4;
-- 03-data-model §3.35): a stock transport order's goods issue (351) of a
-- batch-managed material names its batch, and the stock it puts in
-- transit keeps it: a line in transit names the batch it carries and
-- adds to that batch's stock in transit to its storage location
-- (inventory.transit_batch_stock, beside inventory.transit_stock as
-- inventory.batch_stock is beside inventory.stock), which the goods
-- receipt (101) takes out again under the same batch. A batch's stock in
-- transit is unrestricted, as a line in transit is (000513). Expand only
-- (06 §6.4): a new table, a check dropped that the previous version
-- always passed (it writes no batch in transit), and a movement_stock
-- that does for every movement the previous version writes what it did,
-- since that version refuses a batch-managed material at a stock
-- transport order and so writes no batch-managed stock in transit.

-- The stock of a batch in transit to a storage location of a plant, in
-- its material's base unit, with the plant's company. As
-- inventory.batch_stock: the application writes a row with no quantity
-- before its first movement and locks it; only its movements change its
-- quantity, never below zero.
CREATE TABLE inventory.transit_batch_stock (
  tenant_id            uuid NOT NULL,
  id                   uuid NOT NULL,
  legal_entity_id      uuid NOT NULL,    -- tenancy context: the plant's company
  material_id          uuid NOT NULL,    -- materials context
  plant_id             uuid NOT NULL,    -- tenancy context: the receiving plant
  storage_location_id  uuid NOT NULL,    -- tenancy context: the receiving storage location
  batch_id             uuid NOT NULL,
  quantity             numeric(20,6) NOT NULL DEFAULT 0 CONSTRAINT transit_batch_stock_not_negative CHECK (quantity >= 0),
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT transit_batch_stock_once UNIQUE (tenant_id, material_id, plant_id, storage_location_id, batch_id),
  CONSTRAINT transit_batch_stock_batch_fkey FOREIGN KEY (tenant_id, batch_id, material_id) REFERENCES inventory.batch (tenant_id, id, material_id)
);
-- The list: the tenant's batch stock in transit in the order it was first moved.
CREATE INDEX transit_batch_stock_by_created_at ON inventory.transit_batch_stock (tenant_id, created_at, id);
-- A batch's stock in transit, for the list's batch filter.
CREATE INDEX transit_batch_stock_by_batch ON inventory.transit_batch_stock (tenant_id, batch_id);
SELECT platform.secure_table('inventory.transit_batch_stock'::regclass);
GRANT UPDATE (updated_at) ON inventory.transit_batch_stock TO erp_app;
CREATE TRIGGER transit_batch_stock_from_movements BEFORE INSERT ON inventory.transit_batch_stock FOR EACH ROW EXECUTE FUNCTION inventory.stock_empty();

-- A line in transit may name its batch now; movement_stock holds it to a
-- batch-managed transit stock row.
ALTER TABLE inventory.movement DROP CONSTRAINT movement_batch_not_in_transit;

-- A movement adds its quantity to its stock row's column of its stock
-- type, or to its transit stock row when it is in transit, as 000513 has
-- it; it names a batch exactly when that row's material is batch-managed,
-- in transit too, and adds to the batch's stock there or in transit
-- there likewise; its quantity and value go to its material's valuation
-- in the plant whatever its type.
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
  IF managed <> (NEW.batch_id IS NOT NULL) THEN
    RAISE EXCEPTION 'a movement of a batch-managed material names its batch, and no other movement names one'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'movement_batch';
  END IF;
  IF NEW.batch_id IS NOT NULL AND NEW.in_transit THEN
    UPDATE inventory.transit_batch_stock SET quantity = quantity + NEW.quantity, updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
      AND batch_id = NEW.batch_id;
  ELSIF NEW.batch_id IS NOT NULL THEN
    UPDATE inventory.batch_stock SET quantity = quantity + free, quality_inspection = quality_inspection + inspected, blocked = blocked + held,
      updated_at = now()
    WHERE tenant_id = NEW.tenant_id AND material_id = NEW.material_id AND plant_id = NEW.plant_id AND storage_location_id = NEW.storage_location_id
      AND batch_id = NEW.batch_id;
  END IF;
  IF NEW.batch_id IS NOT NULL AND NOT FOUND THEN
    RAISE EXCEPTION 'a movement of a batch adds to a batch stock row written before it' USING ERRCODE = 'foreign_key_violation',
      CONSTRAINT = 'movement_batch_stock';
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
