-- A planned delivery time (S2l2; ADR-0084 As built S2l2, ADR-0082 As
-- built S2l2; 03-data-model §3.34, §3.37): a material's plant data may
-- name the calendar days an order of it takes to arrive at the plant
-- (SAP MARC's PLIFZ, from memory), set through the plant's governed
-- change as its status is. A planning run dates each lot it proposes of
-- such a material back from the day the lot is needed by that many days:
-- the line keeps the days it dated by, the day the requisition must be
-- ordered by (its first lot's), and what of the proposal cannot arrive in
-- time ordered on the run's day; a period-sized line's lots keep each
-- its own day. The requisition is still needed by the lot's day. Null on
-- a line of a material without one, and on every line of a server
-- before.
--
-- Expand only (06 §6.4): nullable columns the release before neither
-- writes nor reads. During a rolling upgrade a worker of that release
-- plans as before and writes none of the line's (the next run of the new
-- release dates them), and a material change it approves leaves a
-- plant's days as they are (its upsert does not name them).
ALTER TABLE materials.plant_data
  ADD COLUMN planned_delivery_days integer CONSTRAINT plant_data_planned_delivery_days_check CHECK (planned_delivery_days BETWEEN 1 AND 999);
GRANT UPDATE (planned_delivery_days) ON materials.plant_data TO erp_app;
ALTER TABLE mrp.run_line
  ADD COLUMN planned_delivery_days integer CONSTRAINT run_line_planned_delivery_days_check CHECK (planned_delivery_days BETWEEN 1 AND 999),
  ADD COLUMN order_by date,
  ADD COLUMN proposed_late numeric(20,6),
  -- A line is dated back exactly when it proposed and has the days.
  ADD CONSTRAINT run_line_order_by CHECK ((order_by IS NOT NULL) = (planned_delivery_days IS NOT NULL AND requisition_id IS NOT NULL)),
  -- What cannot arrive in time is some of what it proposed.
  ADD CONSTRAINT run_line_proposed_late CHECK (proposed_late IS NULL OR proposed_late > 0 AND proposed_late <= proposed AND order_by IS NOT NULL);
ALTER TABLE mrp.run_line_lot
  ADD COLUMN order_by date,
  ADD CONSTRAINT run_line_lot_order_by CHECK (order_by <= needed_by);
-- A period-sized line's lot is dated back exactly when its line is
-- (mrp.check_run_line_lot, 000506, with the lot's order_by added).
CREATE OR REPLACE FUNCTION mrp.check_run_line_lot() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
      SELECT FROM mrp.run_line l
      WHERE l.tenant_id = NEW.tenant_id AND l.run_id = NEW.run_id AND l.material_id = NEW.material_id
        AND l.lot_size IN ('daily', 'weekly', 'monthly') AND l.lots >= NEW.lot_no
        AND (NEW.order_by IS NULL) = (l.planned_delivery_days IS NULL)) THEN
    RAISE EXCEPTION 'lot % of material % in planning run % is one of its period-sized line''s lots, dated back by its planned delivery time when it has one',
      NEW.lot_no, NEW.material_id, NEW.run_id USING ERRCODE = 'check_violation', CONSTRAINT = 'run_line_lot_of_period_line';
  END IF;
  RETURN NEW;
END $$;
