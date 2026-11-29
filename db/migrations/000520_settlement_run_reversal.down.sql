-- The previous version neither reads nor writes a settlement run's
-- reversal. The reversals of its settlements stay
-- (controlling.order_settlement_reversal), but a run's reversal is the
-- record of what a person asked for and what became of each order, so a
-- reversal is refused rather than dropped (06 §6.4: a down migration
-- loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.settlement_run WHERE reversal_status IS NOT NULL)
      OR EXISTS (SELECT FROM controlling.settlement_run_reversal_order) THEN
    RAISE EXCEPTION 'settlement run reversals exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE controlling.settlement_run_reversal_order;
-- 000510's trigger as it was: a run that ended changes no more.
CREATE OR REPLACE FUNCTION controlling.settlement_run_open() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status IN ('completed', 'failed') THEN
    RAISE EXCEPTION 'settlement run %: it is %, so it changes no more', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_ended_fixed';
  END IF;
  IF NEW.legal_entity_id <> OLD.legal_entity_id OR NEW.fiscal_year <> OLD.fiscal_year OR NEW.fiscal_period <> OLD.fiscal_period
      OR NEW.posting_date <> OLD.posting_date
      OR NEW.operation_id <> OLD.operation_id OR NEW.named_order_ids IS DISTINCT FROM OLD.named_order_ids
      OR (OLD.selected_order_ids IS NOT NULL AND NEW.selected_order_ids IS DISTINCT FROM OLD.selected_order_ids) THEN
    RAISE EXCEPTION 'settlement run %: its company, period, operation and orders do not change', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_ended_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE controlling.settlement_run
  DROP CONSTRAINT settlement_run_reversal_error,
  DROP CONSTRAINT settlement_run_reversal_completed,
  DROP CONSTRAINT settlement_run_reversal_shape,
  DROP COLUMN reversal_error,
  DROP COLUMN reversal_requested_at,
  DROP COLUMN reversal_requested_by,
  DROP COLUMN reversal_operation_id,
  DROP COLUMN reversal_status;
