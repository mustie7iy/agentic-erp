-- lkb (ADR-0087 As built; 03-data-model §3.21): the pick list of a
-- company's fixed assets finds those whose number or description starts
-- with what was typed, whatever the case, as 000696 does for materials:
-- the capitals are stored in asset_number_norm and description_norm by a
-- trigger on every insert and update. Nullable columns, so no table is
-- rewritten (06 §6.4).
ALTER TABLE assets.asset ADD COLUMN asset_number_norm text, ADD COLUMN description_norm text;

CREATE FUNCTION assets.asset_norm() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.asset_number_norm := upper(NEW.asset_number);
  NEW.description_norm := upper(NEW.description);
  RETURN NEW;
END $$;
CREATE TRIGGER asset_norm BEFORE INSERT OR UPDATE ON assets.asset FOR EACH ROW EXECUTE FUNCTION assets.asset_norm();

-- The assets there already. The touch trigger is
-- held off, so the backfill moves no asset's version or updated_at, and
-- so is the transition rule, which lets nothing of a cancelled asset
-- change (000191): the backfill changes neither status nor anything a
-- person entered. The update reads every tenant's rows; master data, so
-- one statement.
SET LOCAL row_security = off;
ALTER TABLE assets.asset DISABLE TRIGGER asset_touch, DISABLE TRIGGER asset_transition;
UPDATE assets.asset SET asset_number_norm = upper(asset_number), description_norm = upper(description) WHERE asset_number_norm IS NULL;
ALTER TABLE assets.asset ENABLE TRIGGER asset_touch, ENABLE TRIGGER asset_transition;
