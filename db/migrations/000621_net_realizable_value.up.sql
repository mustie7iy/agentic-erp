-- Net realisable values and the runs that compare them with the stock's
-- carrying value (V373, IAS 2 ¶9 and ¶28-¶33; ADR-0082 As built V373;
-- 03-data-model §3.35). A person enters or loads the net realisable value
-- of an item, a material's valuation in a plant (the valuation area), for
-- a key date, per the valuation's price unit in its currency, as the price
-- is; a run of a company and key date compares each valuation's carrying
-- value as at the key date with its stock's net realisable value and
-- keeps the write-down each would need. The material's price and stock
-- value are never touched (product owner, 2026-12-21). Expand only: new
-- tables the previous version neither reads nor writes (06 §6.4).

-- A net realisable value of an item for a key date: one per valuation and
-- day, changed in place at its version, never deleted (04 §4.3).
CREATE TABLE inventory.net_realizable_value (
  tenant_id     uuid NOT NULL,
  id            uuid NOT NULL,
  valuation_id  uuid NOT NULL,
  key_date      date NOT NULL,
  price         bigint NOT NULL CONSTRAINT net_realizable_value_price_check CHECK (price >= 0),
  version       integer NOT NULL DEFAULT 1 CONSTRAINT net_realizable_value_version_check CHECK (version >= 1),
  created_at    timestamptz NOT NULL DEFAULT now(),
  created_by    uuid NOT NULL,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT net_realizable_value_once UNIQUE (tenant_id, valuation_id, key_date),
  CONSTRAINT net_realizable_value_valuation_fkey FOREIGN KEY (tenant_id, valuation_id) REFERENCES inventory.valuation (tenant_id, id)
);
-- The list: a key date's values in the order they were entered.
CREATE INDEX net_realizable_value_by_created_at ON inventory.net_realizable_value (tenant_id, created_at, id);
CREATE TRIGGER net_realizable_value_touch BEFORE UPDATE ON inventory.net_realizable_value FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- What a value is of stays as entered: only its price changes.
CREATE FUNCTION inventory.net_realizable_value_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.valuation_id <> OLD.valuation_id OR NEW.key_date <> OLD.key_date THEN
    RAISE EXCEPTION 'a net realisable value''s valuation and key date do not change' USING ERRCODE = 'check_violation',
      CONSTRAINT = 'net_realizable_value_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION inventory.net_realizable_value_fixed() OWNER TO erp_owner;
CREATE TRIGGER net_realizable_value_fixed BEFORE UPDATE ON inventory.net_realizable_value
  FOR EACH ROW EXECUTE FUNCTION inventory.net_realizable_value_fixed();
CREATE TRIGGER net_realizable_value_no_delete BEFORE DELETE ON inventory.net_realizable_value
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('inventory.net_realizable_value'::regclass);
REVOKE UPDATE ON inventory.net_realizable_value FROM erp_app;
GRANT UPDATE (price, version, updated_by) ON inventory.net_realizable_value TO erp_app;

-- A run of a company as at a key date: its totals in the company's
-- currency, as computed. Insert-only.
CREATE TABLE inventory.nrv_run (
  tenant_id           uuid NOT NULL,
  id                  uuid NOT NULL,
  legal_entity_id     uuid NOT NULL,    -- tenancy context
  key_date            date NOT NULL,
  currency            char(3) NOT NULL REFERENCES ref.currency,
  status              text NOT NULL DEFAULT 'computed' CONSTRAINT nrv_run_status_check CHECK (status IN ('computed')),
  carrying_value      bigint NOT NULL,  -- any sign: its lines' (nrv_run_line)
  write_down          bigint NOT NULL CONSTRAINT nrv_run_write_down_check CHECK (write_down >= 0),
  line_count          integer NOT NULL CONSTRAINT nrv_run_line_count_check CHECK (line_count >= 1),
  without_value       integer NOT NULL CONSTRAINT nrv_run_without_value_check CHECK (without_value >= 0),
  written_down        integer NOT NULL CONSTRAINT nrv_run_written_down_check CHECK (written_down >= 0),
  negative_value      integer NOT NULL CONSTRAINT nrv_run_negative_value_check CHECK (negative_value >= 0),
  created_at          timestamptz NOT NULL DEFAULT now(),
  created_by          uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- Lines without a value and lines written down are lines, and none is
  -- both; lines worth less than nothing are lines, never written down.
  CONSTRAINT nrv_run_counts CHECK (without_value + written_down <= line_count AND negative_value + written_down <= line_count),
  -- Something written down, or nothing.
  CONSTRAINT nrv_run_written CHECK ((written_down = 0) = (write_down = 0))
);
-- The list: the tenant's runs, the latest first, in the order its pages are read.
CREATE INDEX nrv_run_by_created_at ON inventory.nrv_run (tenant_id, created_at, id);
CREATE TRIGGER nrv_run_insert_only BEFORE UPDATE OR DELETE ON inventory.nrv_run FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('inventory.nrv_run'::regclass);

-- A run's line: a valuation with stock as at the key date, its quantity and
-- carrying value then, the net realisable value entered for it (none when
-- none was), that value of its stock and the write-down it needs.
-- Insert-only.
CREATE TABLE inventory.nrv_run_line (
  tenant_id              uuid NOT NULL,
  run_id                 uuid NOT NULL,
  line_no                integer NOT NULL CONSTRAINT nrv_run_line_line_no_check CHECK (line_no >= 1),
  valuation_id           uuid NOT NULL,
  material_id            uuid NOT NULL,    -- materials context
  plant_id               uuid NOT NULL,    -- tenancy context: an org unit of kind plant
  valuation_class        text NOT NULL,
  price_unit             integer NOT NULL CONSTRAINT nrv_run_line_price_unit_check CHECK (price_unit BETWEEN 1 AND 10000),
  quantity               numeric(20,6) NOT NULL CONSTRAINT nrv_run_line_quantity_check CHECK (quantity > 0),
  carrying_value         bigint NOT NULL,  -- below zero when a revaluation dated before the key date reached stock received after it
  net_realizable_value_id uuid,
  price                  bigint CONSTRAINT nrv_run_line_price_check CHECK (price >= 0),
  net_realizable_value   bigint,
  write_down             bigint NOT NULL CONSTRAINT nrv_run_line_write_down_check CHECK (write_down >= 0),
  PRIMARY KEY (tenant_id, run_id, line_no),
  CONSTRAINT nrv_run_line_valuation_once UNIQUE (tenant_id, run_id, valuation_id),
  CONSTRAINT nrv_run_line_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES inventory.nrv_run (tenant_id, id),
  CONSTRAINT nrv_run_line_valuation_fkey FOREIGN KEY (tenant_id, valuation_id) REFERENCES inventory.valuation (tenant_id, id),
  CONSTRAINT nrv_run_line_value_fkey FOREIGN KEY (tenant_id, net_realizable_value_id) REFERENCES inventory.net_realizable_value (tenant_id, id),
  -- A value entered gives its price and the stock's value; none, neither.
  CONSTRAINT nrv_run_line_valued CHECK ((net_realizable_value_id IS NULL) = (price IS NULL) AND (price IS NULL) = (net_realizable_value IS NULL)),
  -- The stock's net realisable value is its quantity at the price per price
  -- unit, rounded half away from zero, by integer division of numerics as
  -- the application computes it (as valuation_standard_value).
  CONSTRAINT nrv_run_line_value CHECK (net_realizable_value = div(2 * quantity * price + price_unit, 2 * price_unit)),
  -- The write-down is what the carrying value exceeds the net realisable
  -- value by, nothing when it does not or no value was entered (IAS 2 ¶9).
  CONSTRAINT nrv_run_line_write_down CHECK (write_down = greatest(carrying_value - coalesce(net_realizable_value, carrying_value), 0))
);
-- The foreign keys' lookups.
CREATE INDEX nrv_run_line_by_valuation ON inventory.nrv_run_line (tenant_id, valuation_id);
CREATE INDEX nrv_run_line_by_value ON inventory.nrv_run_line (tenant_id, net_realizable_value_id);
CREATE TRIGGER nrv_run_line_insert_only BEFORE UPDATE OR DELETE ON inventory.nrv_run_line FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('inventory.nrv_run_line'::regclass);

UPDATE ref.permission SET description = 'Value materials in plants, change their valuation class and change their prices, which revalues their '
  || 'stock; enter net realisable values and compute write-down runs (V373)' WHERE code = 'inventory.valuation.write';
UPDATE ref.permission SET description = 'View the valuations of materials in plants and their price changes, net realisable values and '
  || 'write-down runs' WHERE code = 'inventory.valuation.read';
