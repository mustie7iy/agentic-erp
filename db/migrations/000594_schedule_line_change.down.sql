-- The previous release knows no deleted line: it would show one as
-- scheduled and call it off, so the down refuses rather than bringing
-- deleted lines back (06 §6.4: a down migration loses no data). A changed
-- line keeps its date and quantity, which the previous release reads as
-- entered. Row-level security is off so every tenant's rows are read.
SET LOCAL row_security = off;
DO $$
BEGIN
  IF EXISTS (SELECT FROM procurement.schedule_line WHERE is_deleted) THEN
    RAISE EXCEPTION 'schedule lines were deleted; 000594 cannot be reverted without bringing them back (schedule_line_deletions_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_deletions_kept';
  END IF;
END $$;

REVOKE UPDATE (delivery_date, quantity, is_deleted) ON procurement.schedule_line FROM erp_app;
DROP TRIGGER schedule_line_change_checked ON procurement.schedule_line;
DROP FUNCTION procurement.check_schedule_line_change();

CREATE OR REPLACE FUNCTION procurement.check_schedule_line_call_off() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.purchase_order_id IS NOT NULL THEN
      RAISE EXCEPTION 'schedule line % is entered not called off', NEW.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_starts_scheduled';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.purchase_order_id IS NOT NULL THEN
    RAISE EXCEPTION 'schedule line % was called off: it is fixed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_called_off_once';
  END IF;
  IF NOT EXISTS (SELECT FROM procurement.purchase_order o WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.purchase_order_id
      AND o.contract_id = NEW.contract_id) THEN
    RAISE EXCEPTION 'schedule line % is called off as a purchase order against its own scheduling agreement', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_order_of_agreement';
  END IF;
  RETURN NEW;
END $$;

ALTER TABLE procurement.schedule_line DROP COLUMN is_deleted;
