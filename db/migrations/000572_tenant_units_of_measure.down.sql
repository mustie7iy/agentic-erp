-- Reverts 000572: refused while a tenant has a unit of its own, which the
-- foreign keys to ref.unit_of_measure restored here would not accept (06
-- §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.unit_of_measure) THEN
    RAISE EXCEPTION 'tenants have units of measure of their own; 000572 is not reverted'
      USING ERRCODE = 'object_in_use', CONSTRAINT = 'unit_of_measure_down';
  END IF;
END $$;

DO $$
DECLARE
  t record;
BEGIN
  FOR t IN SELECT tr.tgname, tr.tgrelid::regclass AS tbl, (string_to_array(encode(tr.tgargs, 'escape'), '\000'))[1] AS conname,
      (string_to_array(encode(tr.tgargs, 'escape'), '\000'))[2] AS col
    FROM pg_trigger tr JOIN pg_class c ON c.oid = tr.tgrelid
    WHERE tr.tgfoid = 'materials.unit_known'::regproc AND NOT c.relispartition
    ORDER BY tr.tgrelid::regclass::text, tr.tgname
  LOOP
    EXECUTE format('DROP TRIGGER %I ON %s', t.tgname, t.tbl);
    EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I FOREIGN KEY (%I) REFERENCES ref.unit_of_measure', t.tbl, t.conname, t.col);
  END LOOP;
END $$;

-- unit_measure_of_unit as 000495 left it.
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
      JOIN ref.unit_of_measure r ON r.code = x.code WHERE r.dimension <> x.dimension) THEN
    RAISE EXCEPTION 'a weight is in a unit of mass, a volume in one of volume, a length in one of length'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'unit_measure_dimension';
  END IF;
  RETURN NEW;
END $$;

DROP TRIGGER standard_unit_fixed ON ref.unit_of_measure;
DROP TRIGGER unit_of_measure_not_truncated ON ref.unit_of_measure;
DROP FUNCTION materials.standard_unit_fixed();
DROP VIEW ref.unit_of_measure_all;
DROP TABLE materials.unit_of_measure;
DROP FUNCTION materials.unit_of_measure_fixed();
DROP FUNCTION materials.unit_of_measure_not_truncated();
DROP FUNCTION materials.unit_of_measure_removable();
DROP FUNCTION materials.unit_named(uuid, text);
DROP FUNCTION materials.unit_in_use(uuid, text);
DROP FUNCTION materials.unit_known();
DROP FUNCTION materials.unit_of_measure_not_standard();
