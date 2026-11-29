-- A change that waits for, or holds, a confirmation that its material is
-- no duplicate of a similar one, which the previous version cannot hold,
-- is refused rather than dropped (06 §6.4: a down migration loses no
-- data); with none, the down drops what 000512 added. 000514's and
-- 000513's downs drop the indexes that use pg_trgm first, concurrently; a
-- down of 000512 alone (TestDownsRevert) drops any left here.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.material_change WHERE duplicate_confirmation_required) THEN
    RAISE EXCEPTION 'material changes list similar duplicates to confirm; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE materials.material_change
  DROP CONSTRAINT material_change_confirmation_kind_check,
  DROP CONSTRAINT material_change_duplicates_confirmed_check,
  DROP COLUMN duplicates_confirmed_at,
  DROP COLUMN duplicates_confirmed_by,
  DROP COLUMN duplicate_confirmation_required;
DROP INDEX IF EXISTS materials.material_description_text_similar, materials.material_description_similar;
DROP EXTENSION IF EXISTS pg_trgm;
