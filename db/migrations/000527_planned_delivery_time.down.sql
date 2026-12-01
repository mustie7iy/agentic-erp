-- Planned delivery times, and run lines dated back by one, which the
-- previous version cannot hold, are refused rather than dropped (06 §6.4:
-- a down migration loses no data); with neither, the down reverts what
-- 000527 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM materials.plant_data WHERE planned_delivery_days IS NOT NULL)
     OR EXISTS (SELECT FROM mrp.run_line WHERE planned_delivery_days IS NOT NULL) THEN
    RAISE EXCEPTION 'planned delivery times exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
CREATE OR REPLACE FUNCTION mrp.check_run_line_lot() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
      SELECT FROM mrp.run_line l
      WHERE l.tenant_id = NEW.tenant_id AND l.run_id = NEW.run_id AND l.material_id = NEW.material_id
        AND l.lot_size IN ('daily', 'weekly', 'monthly') AND l.lots >= NEW.lot_no) THEN
    RAISE EXCEPTION 'lot % of material % in planning run % is one of its period-sized line''s lots', NEW.lot_no, NEW.material_id, NEW.run_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'run_line_lot_of_period_line';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE mrp.run_line_lot DROP CONSTRAINT run_line_lot_order_by, DROP COLUMN order_by;
ALTER TABLE mrp.run_line DROP CONSTRAINT run_line_proposed_late, DROP CONSTRAINT run_line_order_by,
  DROP COLUMN proposed_late, DROP COLUMN order_by, DROP COLUMN planned_delivery_days;
REVOKE UPDATE (planned_delivery_days) ON materials.plant_data FROM erp_app;
ALTER TABLE materials.plant_data DROP COLUMN planned_delivery_days;
