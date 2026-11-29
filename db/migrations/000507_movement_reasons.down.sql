-- Movements that name a reason, which the previous version cannot hold,
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.movement WHERE reason_code IS NOT NULL) THEN
    RAISE EXCEPTION 'goods movements naming a reason exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE inventory.movement DROP COLUMN reason_code;
