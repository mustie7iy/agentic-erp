-- lkb (ADR-0087 As built; 03-data-model §3.34): the pick list of materials
-- finds those whose number or default description starts with what was
-- typed, whatever the case. Row-level security lets an index answer a
-- comparison on a stored column only, not on lower() or upper() of one
-- (neither is leakproof), so the capitals are stored: number_norm and
-- description_norm, written by a trigger on every insert and update, for
-- every writer. Nullable columns, so no table is rewritten (06 §6.4).
ALTER TABLE materials.material ADD COLUMN number_norm text, ADD COLUMN description_norm text;

CREATE FUNCTION materials.material_norm() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.number_norm := upper(NEW.number);
  NEW.description_norm := upper(NEW.description);
  RETURN NEW;
END $$;
CREATE TRIGGER material_norm BEFORE INSERT OR UPDATE ON materials.material FOR EACH ROW EXECUTE FUNCTION materials.material_norm();

-- The materials there already. The touch trigger is
-- held off, so the backfill moves no material's version or updated_at:
-- nothing a person did changed them. The update reads every tenant's
-- rows; master data, so one statement.
SET LOCAL row_security = off;
ALTER TABLE materials.material DISABLE TRIGGER material_touch;
UPDATE materials.material SET number_norm = upper(number), description_norm = upper(description) WHERE number_norm IS NULL;
ALTER TABLE materials.material ENABLE TRIGGER material_touch;
