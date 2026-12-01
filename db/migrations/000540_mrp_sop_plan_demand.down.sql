-- A run that read an S&OP plan as demand, or was started to, and the
-- versions' splits by material and plant, which the previous version cannot
-- hold, are refused rather than dropped (06 §6.4: a down migration loses no
-- data). With none, the down drops what 000540 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM mrp.run WHERE sop_plan_demand) OR EXISTS (SELECT FROM mrp.run_line WHERE plan_quantity IS NOT NULL)
     OR EXISTS (SELECT FROM mrp.sop_plan_split) THEN
    RAISE EXCEPTION 'planning runs with the S&OP plan as demand or S&OP plan splits by material and plant exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE mrp.run_line DROP CONSTRAINT run_line_plan_demand, DROP COLUMN plan_demand, DROP COLUMN plan_quantity;
DROP TRIGGER run_sop_plan ON mrp.run;
DROP FUNCTION mrp.run_sop_plan();
ALTER TABLE mrp.run DROP CONSTRAINT run_sop_plan_demand, DROP CONSTRAINT run_sop_plan_fkey, DROP COLUMN sop_plan_id, DROP COLUMN sop_plan_demand;
ALTER TABLE mrp.sop_plan DROP CONSTRAINT sop_plan_company_key;
DROP TABLE mrp.sop_plan_split;
DROP FUNCTION mrp.sop_plan_split_written();
