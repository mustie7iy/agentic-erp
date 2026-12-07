-- The tenant's own units of measure (V336; ADR-0082 As built V336;
-- 03-data-model §3.34): beside the platform's standard list
-- (ref.unit_of_measure, the same for every tenant), a tenant adds units
-- of its own, such as a carton of twelve (SAP's T006 maintained in CUNI,
-- with its ISO code T006-ISOCODE, from memory): a code of the standard
-- list's form that no standard unit has, a name, a dimension or none, the
-- decimals a quantity in it may have, and the UN/ECE Recommendation 20
-- code kept for an external format that needs a standard code. A unit is
-- retired from new use and removed only while nothing names it; nothing
-- is deleted (000011).
--
-- Every column that named a standard unit by a foreign key to
-- ref.unit_of_measure now names a standard unit or one of its tenant's
-- own: the foreign key, which cannot reach a tenant's row, becomes a
-- trigger raising under the same name (materials.unit_known), so the problem
-- mappings of the constraints keep their names, and a new column's
-- trigger is found by materials.unit_in_use without listing it here.
--
-- Expand only (06 §6.4): the previous version writes only standard units,
-- which the triggers accept as the foreign keys did, and never reads the
-- new table.
CREATE TABLE materials.unit_of_measure (
  tenant_id      uuid NOT NULL,
  id             uuid NOT NULL,
  code           text NOT NULL CONSTRAINT unit_of_measure_code_check CHECK (code ~ '^[A-Z0-9]{1,6}$'),
  name           text NOT NULL CONSTRAINT unit_of_measure_name_check CHECK (length(name) BETWEEN 1 AND 60 AND length(trim(name)) > 0),
  dimension      text CONSTRAINT unit_of_measure_dimension_check CHECK (dimension IN ('count', 'mass', 'length', 'area', 'volume', 'time', 'energy')),
  decimals       smallint NOT NULL CONSTRAINT unit_of_measure_decimals_check CHECK (decimals BETWEEN 0 AND 6),
  external_code  text CONSTRAINT unit_of_measure_external_code_check CHECK (external_code ~ '^[A-Z0-9]{2,3}$'),
  version        integer NOT NULL DEFAULT 1 CONSTRAINT unit_of_measure_version_check CHECK (version >= 1),
  created_at     timestamptz NOT NULL DEFAULT now(),
  created_by     uuid NOT NULL,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid NOT NULL,
  retired_at     timestamptz,
  retired_by     uuid,
  removed_at     timestamptz,
  removed_by     uuid,
  CONSTRAINT unit_of_measure_retired_check CHECK ((retired_at IS NULL) = (retired_by IS NULL)),
  CONSTRAINT unit_of_measure_removed_check CHECK ((removed_at IS NULL) = (removed_by IS NULL)),
  CONSTRAINT unit_of_measure_code_once PRIMARY KEY (tenant_id, code),
  CONSTRAINT unit_of_measure_id_once UNIQUE (tenant_id, id)
);
SELECT platform.secure_table('materials.unit_of_measure'::regclass);

-- A tenant's unit never takes a standard unit's code, so a code names one
-- unit in the tenant whichever list it is on. A standard unit added later
-- with a tenant's code is the platform's to rename first.
CREATE FUNCTION materials.unit_of_measure_not_standard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT FROM ref.unit_of_measure WHERE code = NEW.code) THEN
    RAISE EXCEPTION 'unit % is a standard unit of measure', NEW.code
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'unit_of_measure_not_standard';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER unit_of_measure_not_standard BEFORE INSERT ON materials.unit_of_measure
  FOR EACH ROW EXECUTE FUNCTION materials.unit_of_measure_not_standard();

-- A unit's code, dimension and decimals stay as created (what documents
-- in it mean); its name, its external code and whether it is retired
-- change; removed, it changes no more. The column grants hold the
-- application role; the trigger below holds every role, as the foreign
-- keys' referenced side did.
REVOKE UPDATE ON materials.unit_of_measure FROM erp_app;
GRANT UPDATE (name, external_code, version, updated_at, updated_by, retired_at, retired_by, removed_at, removed_by)
  ON materials.unit_of_measure TO erp_app;

-- materials.unit_known(constraint, column) is the foreign key a column
-- naming a unit of measure had: the unit is a standard one or one of the
-- row's tenant's own, not removed (a retired one is still named: a
-- material's documents keep the units it has). It locks the unit's row as
-- the foreign key did: a standard one FOR KEY SHARE, as PostgreSQL's
-- referential integrity check does, so a writer waits behind a
-- transaction holding it as before; a tenant's FOR SHARE, so a removal
-- (an update of removed_at, which KEY SHARE would let pass) waits for the
-- row naming it and then finds it (materials.unit_in_use). Security
-- definer: the role writing the row may read the unit but not lock it.
CREATE FUNCTION materials.unit_known() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  unit text := to_jsonb(NEW) ->> TG_ARGV[1];
BEGIN
  IF unit IS NULL THEN
    RETURN NULL;
  END IF;
  PERFORM FROM ref.unit_of_measure WHERE code = unit FOR KEY SHARE;
  IF FOUND THEN
    RETURN NULL;
  END IF;
  PERFORM FROM materials.unit_of_measure WHERE tenant_id = NEW.tenant_id AND code = unit AND removed_at IS NULL FOR SHARE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'unit of measure % is not a unit of the tenant (%)', unit, TG_ARGV[0]
      USING ERRCODE = 'foreign_key_violation', CONSTRAINT = TG_ARGV[0], TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA, COLUMN = TG_ARGV[1];
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION materials.unit_known() OWNER TO erp_owner;
REVOKE EXECUTE ON FUNCTION materials.unit_known() FROM PUBLIC; -- a trigger's function needs no grant to fire

-- Each foreign key to ref.unit_of_measure becomes a trigger on its column
-- raising under the foreign key's name (a partitioned table's on the
-- parent, which its partitions take), named RI_ and that name so it fires
-- first among the table's AFTER triggers, where the foreign key's did. It
-- fires on a change of the row's tenant too: the unit is the tenant's.
DO $$
DECLARE
  fk record;
BEGIN
  FOR fk IN SELECT c.conname, c.conrelid::regclass AS tbl, a.attname
    FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
    WHERE c.contype = 'f' AND c.confrelid = 'ref.unit_of_measure'::regclass AND c.conparentid = 0
    ORDER BY c.conrelid::regclass::text, c.conname
  LOOP
    EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', fk.tbl, fk.conname);
    EXECUTE format('CREATE TRIGGER %I AFTER INSERT OR UPDATE OF %I, tenant_id ON %s FOR EACH ROW WHEN (NEW.%I IS NOT NULL) '
      'EXECUTE FUNCTION materials.unit_known(%L, %L)', left('RI_' || fk.conname, 63), fk.attname, fk.tbl, fk.attname, fk.conname, fk.attname);
  END LOOP;
END $$;

-- materials.unit_in_use reports whether a row of the tenant names the unit
-- in a column materials.unit_known guards, read from the triggers
-- themselves, so a column added later is counted without a list here. It
-- reads under the session tenant's row-level security, so it answers only
-- for that tenant: asked for another, or with none set (a migration, an
-- owner session), it refuses rather than answer "not in use" from rows it
-- cannot see.
CREATE FUNCTION materials.unit_in_use(tenant uuid, unit text) RETURNS boolean
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  t record;
  used boolean;
BEGIN
  IF tenant IS DISTINCT FROM platform.current_tenant() THEN
    RAISE EXCEPTION 'units in use are read for the session''s tenant only'
      USING ERRCODE = 'insufficient_privilege', CONSTRAINT = 'unit_of_measure_tenant';
  END IF;
  -- tgargs is NUL-separated; encode(..., 'escape') renders NUL as \000.
  FOR t IN SELECT DISTINCT tr.tgrelid::regclass AS tbl, (string_to_array(encode(tr.tgargs, 'escape'), '\000'))[2] AS col
    FROM pg_trigger tr JOIN pg_class c ON c.oid = tr.tgrelid
    WHERE tr.tgfoid = 'materials.unit_known'::regproc AND NOT c.relispartition
  LOOP
    EXECUTE format('SELECT EXISTS (SELECT FROM %s WHERE tenant_id = $1 AND %I = $2)', t.tbl, t.col) INTO used USING tenant, unit;
    IF used THEN
      RETURN true;
    END IF;
  END LOOP;
  RETURN false;
END $$;
ALTER FUNCTION materials.unit_in_use(uuid, text) OWNER TO erp_owner;
REVOKE EXECUTE ON FUNCTION materials.unit_in_use(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION materials.unit_in_use(uuid, text) TO erp_app;

-- materials.unit_named refuses a removal or a delete outside READ
-- COMMITTED: there its read, under the unit's row lock, takes a fresh
-- snapshot and sees a row naming the unit committed while it waited;
-- above it the transaction's snapshot would miss that row, which
-- PostgreSQL's own check catches with a crosscheck snapshot. Left
-- executable by every role: it runs as its caller (the role writing, or
-- erase_tenant's owner) and only delegates to unit_in_use, whose grant
-- and tenant check decide.
CREATE FUNCTION materials.unit_named(tenant uuid, unit text) RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'a unit of measure is removed at READ COMMITTED only' USING ERRCODE = 'serialization_failure';
  END IF;
  RETURN materials.unit_in_use(tenant, unit);
END $$;

-- A unit named anywhere is not removed (retired instead).
CREATE FUNCTION materials.unit_of_measure_removable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF materials.unit_named(NEW.tenant_id, NEW.code) THEN
    RAISE EXCEPTION 'unit of measure % is in use', NEW.code USING ERRCODE = 'check_violation', CONSTRAINT = 'unit_of_measure_in_use';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER unit_of_measure_removable BEFORE UPDATE OF removed_at ON materials.unit_of_measure
  FOR EACH ROW WHEN (OLD.removed_at IS NULL AND NEW.removed_at IS NOT NULL) EXECUTE FUNCTION materials.unit_of_measure_removable();

-- The referenced side, as a foreign key's (for every role, the owner and
-- migrations included): a unit's code, tenant, dimension and decimals never
-- change and a removed unit changes no more; a unit is deleted only while
-- nothing names it, raising foreign_key_violation as the foreign key's
-- NO ACTION did, so the tenant's erasure (platform.erase_tenant, which
-- retries a table refused so) deletes it after the rows naming it.
CREATE FUNCTION materials.unit_of_measure_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF materials.unit_named(OLD.tenant_id, OLD.code) THEN
      RAISE EXCEPTION 'unit of measure % is in use', OLD.code USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'unit_of_measure_referenced';
    END IF;
    RETURN OLD;
  END IF;
  IF OLD.removed_at IS NOT NULL OR (NEW.tenant_id, NEW.code, NEW.dimension, NEW.decimals) IS DISTINCT FROM (OLD.tenant_id, OLD.code, OLD.dimension, OLD.decimals) THEN
    RAISE EXCEPTION 'a unit''s code, tenant, dimension and decimals stay as created, and a removed unit changes no more'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'unit_of_measure_fixed';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER unit_of_measure_fixed BEFORE UPDATE OR DELETE ON materials.unit_of_measure
  FOR EACH ROW EXECUTE FUNCTION materials.unit_of_measure_fixed();

-- The standard list's side: a standard unit is never deleted or recoded
-- (a migration that must retire one drops this trigger knowingly and
-- moves what names it first), and one added takes no tenant's code. Row
-- security off: the check reads every tenant's units, so it runs for a
-- role that bypasses row-level security (a migration) and fails for any
-- other rather than read only one tenant's.
CREATE FUNCTION materials.standard_unit_fixed() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp SET row_security = off AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF EXISTS (SELECT FROM materials.unit_of_measure WHERE code = NEW.code) THEN
      RAISE EXCEPTION 'unit % is a unit of a tenant''s own', NEW.code USING ERRCODE = 'unique_violation', CONSTRAINT = 'unit_of_measure_not_standard';
    END IF;
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'standard unit of measure % is not deleted or recoded', OLD.code USING ERRCODE = 'restrict_violation', CONSTRAINT = 'standard_unit_fixed';
END $$;
CREATE TRIGGER standard_unit_fixed BEFORE INSERT OR DELETE OR UPDATE OF code ON ref.unit_of_measure
  FOR EACH ROW EXECUTE FUNCTION materials.standard_unit_fixed();

-- TRUNCATE fires no row trigger; a foreign key refused it on a referenced
-- table, so both lists refuse it.
CREATE FUNCTION materials.unit_of_measure_not_truncated() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION '%.% is not truncated: rows name its units', TG_TABLE_SCHEMA, TG_TABLE_NAME
    USING ERRCODE = 'restrict_violation', CONSTRAINT = 'unit_of_measure_not_truncated';
END $$;
CREATE TRIGGER unit_of_measure_not_truncated BEFORE TRUNCATE ON ref.unit_of_measure
  FOR EACH STATEMENT EXECUTE FUNCTION materials.unit_of_measure_not_truncated();
CREATE TRIGGER unit_of_measure_not_truncated BEFORE TRUNCATE ON materials.unit_of_measure
  FOR EACH STATEMENT EXECUTE FUNCTION materials.unit_of_measure_not_truncated();

-- The standard units and the tenant's own, as every context reads the
-- units it may name (a removed unit is none; a retired one is, flagged):
-- security invoker, so the tenant's own are its row-level security's.
CREATE VIEW ref.unit_of_measure_all WITH (security_invoker = true) AS
  SELECT code, name, dimension, NULL::smallint AS decimals, NULL::text AS external_code, true AS standard, false AS retired
  FROM ref.unit_of_measure
  UNION ALL
  SELECT code, name, dimension, decimals, external_code, false, retired_at IS NOT NULL
  FROM materials.unit_of_measure WHERE removed_at IS NULL;
ALTER VIEW ref.unit_of_measure_all OWNER TO erp_owner;
GRANT SELECT ON ref.unit_of_measure_all TO erp_app, erp_readonly;

-- A material's measures are in units of their kind, a tenant's own
-- included (000495's check, reading the units the tenant may name).
CREATE OR REPLACE FUNCTION materials.unit_measure_of_unit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.removed_at IS NULL AND NOT EXISTS (SELECT FROM materials.material m
      WHERE m.tenant_id = NEW.tenant_id AND m.id = NEW.material_id AND m.base_uom_code = NEW.uom_code)
    AND NOT EXISTS (SELECT FROM materials.unit_conversion u
      WHERE u.tenant_id = NEW.tenant_id AND u.material_id = NEW.material_id AND u.uom_code = NEW.uom_code AND u.removed_at IS NULL) THEN
    RAISE EXCEPTION 'measures are of the material''s base unit or of an alternative unit it has'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'unit_measure_of_unit';
  END IF;
  IF EXISTS (SELECT FROM (VALUES (NEW.weight_uom, 'mass'), (NEW.volume_uom, 'volume'), (NEW.dimension_uom, 'length')) AS x (code, dimension)
      JOIN (SELECT code, dimension FROM ref.unit_of_measure UNION ALL
            SELECT code, dimension FROM materials.unit_of_measure t WHERE t.tenant_id = NEW.tenant_id) r ON r.code = x.code
      WHERE r.dimension IS DISTINCT FROM x.dimension) THEN
    RAISE EXCEPTION 'a weight is in a unit of mass, a volume in one of volume, a length in one of length'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'unit_measure_dimension';
  END IF;
  RETURN NEW;
END $$;
