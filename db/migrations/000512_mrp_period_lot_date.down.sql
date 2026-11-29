-- Lots dated at their period's start, which the previous version cannot
-- hold, are refused rather than dropped (06 §6.4: a down migration loses
-- no data): a plan or a run line dated so. A line dated by its first
-- requirement dates is what the previous version writes without saying
-- so, and a plan's default is its only behaviour; with neither dated at
-- the period's start, the down drops what 000512 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM mrp.material_plan WHERE period_lot_date = 'period_start')
     OR EXISTS (SELECT FROM mrp.run_line WHERE period_lot_date = 'period_start') THEN
    RAISE EXCEPTION 'period lots dated at their period''s start exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE mrp.run_line DROP CONSTRAINT run_line_period_lot_date_fields, DROP COLUMN period_lot_date;
ALTER TABLE mrp.material_plan DROP CONSTRAINT material_plan_period_lot_date_fields, DROP COLUMN period_lot_date;
