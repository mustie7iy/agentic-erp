-- Reversals that name a reason of their own, which the previous version
-- cannot hold, are refused rather than dropped (06 §6.4: a down migration
-- loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.material_document WHERE reason_code IS NOT NULL) THEN
    RAISE EXCEPTION 'reversals naming a reason of their own exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE inventory.material_document DROP COLUMN reason_code;
