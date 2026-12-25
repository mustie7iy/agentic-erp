-- Push-out tolerances and rescheduling proposals, which the previous
-- version cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data); with none, the down reverts what 000686
-- added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM mrp.material_plan WHERE push_out_tolerance_days IS NOT NULL)
     OR EXISTS (SELECT FROM mrp.run_line WHERE push_out_tolerance_days IS NOT NULL)
     OR EXISTS (SELECT FROM mrp.run_line_reschedule) THEN
    RAISE EXCEPTION 'push-out tolerances or rescheduling proposals exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE mrp.run_line_reschedule;
ALTER TABLE mrp.run_line DROP COLUMN push_out_tolerance_days;
ALTER TABLE mrp.material_plan DROP COLUMN push_out_tolerance_days;
