-- Plants that carry a status, which the previous version cannot hold,
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.plant_data WHERE status IS NOT NULL) THEN
    RAISE EXCEPTION 'materials with a status at a plant exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (status, status_valid_from) ON materials.plant_data FROM erp_app;
ALTER TABLE materials.plant_data DROP CONSTRAINT plant_data_status_valid_from_check, DROP COLUMN status_valid_from, DROP COLUMN status;
