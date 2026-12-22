-- Reverts 000600: refused while a mass change exists, so no material
-- change loses the mass change that opened it and decided it (06 §6.4: a
-- down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.material_mass_change) THEN
    RAISE EXCEPTION 'material mass changes exist; 000600 is not reverted' USING ERRCODE = 'object_in_use';
  END IF;
END $$;
DROP INDEX materials.material_change_by_mass_change;
ALTER TABLE materials.material_change DROP COLUMN mass_change_id;
DROP TABLE materials.material_mass_change;
