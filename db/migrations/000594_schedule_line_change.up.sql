-- A schedule line changed or deleted (V186; ADR-0070 §6): a line not yet
-- called off has its delivery date or quantity changed, or is deleted,
-- while its scheduling agreement is active. A deleted line is kept (no
-- hard deletes) and keeps its number, so the next line entered is
-- numbered after it and every record of the line still names one line;
-- it is then fixed and is not called off. A line called off stays fixed
-- as before (schedule_line_called_off_once). What a line asks for of
-- (its agreement, its item, its number) never changes: the column grant
-- below gives the application role the date, the quantity and the
-- deletion beside what a call-off sets. Expand only: a column with a
-- default, which the previous version neither reads nor writes, and a
-- trigger that refuses only what it never does (06 §6.4).
ALTER TABLE procurement.schedule_line
  ADD COLUMN is_deleted boolean NOT NULL DEFAULT false;

-- The call-off rule of 000302, now that a line also changes without being
-- called off: an update that leaves the line not called off is the new
-- trigger's to judge; one that calls it off still names an order against
-- the line's own agreement.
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
  IF NEW.purchase_order_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT FROM procurement.purchase_order o WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.purchase_order_id
      AND o.contract_id = NEW.contract_id) THEN
    RAISE EXCEPTION 'schedule line % is called off as a purchase order against its own scheduling agreement', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_order_of_agreement';
  END IF;
  RETURN NEW;
END $$;

-- A line is entered live. A deleted line is fixed. A call-off takes the
-- line as it stands: it changes nothing else of it in the same write. A
-- change or deletion is made while the agreement is active, and a changed
-- date lies within its validity; the contract is read FOR SHARE, as when
-- a line is entered, so neither runs beside a change of the contract in
-- progress (its termination, its expiry).
CREATE FUNCTION procurement.check_schedule_line_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  c procurement.contract%ROWTYPE;
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.is_deleted THEN
      RAISE EXCEPTION 'schedule line % is entered not deleted', NEW.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_starts_live';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.is_deleted THEN
    RAISE EXCEPTION 'schedule line % was deleted: it is fixed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_deleted_fixed';
  END IF;
  IF (NEW.delivery_date, NEW.quantity, NEW.is_deleted) IS NOT DISTINCT FROM (OLD.delivery_date, OLD.quantity, OLD.is_deleted) THEN
    RETURN NEW;
  END IF;
  IF NEW.purchase_order_id IS DISTINCT FROM OLD.purchase_order_id THEN
    RAISE EXCEPTION 'schedule line % is called off as it stands: not changed or deleted with its call-off', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_called_off_as_entered';
  END IF;
  SELECT * INTO c FROM procurement.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id FOR SHARE;
  IF NOT FOUND THEN
    RETURN NEW; -- schedule_line_item_fkey keeps a line's contract there
  END IF;
  IF c.status <> 'active' THEN
    RAISE EXCEPTION 'scheduling agreement % is %: only an active one has its schedule changed', c.document_number, c.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_of_active_agreement';
  END IF;
  IF NEW.delivery_date NOT BETWEEN c.valid_from AND c.valid_to THEN
    RAISE EXCEPTION 'scheduling agreement % is valid from % to %: a schedule line is due within it', c.document_number, c.valid_from, c.valid_to
      USING ERRCODE = 'check_violation', CONSTRAINT = 'schedule_line_within_validity';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION procurement.check_schedule_line_change() OWNER TO erp_owner;
CREATE TRIGGER schedule_line_change_checked BEFORE INSERT OR UPDATE ON procurement.schedule_line
  FOR EACH ROW EXECUTE FUNCTION procurement.check_schedule_line_change();

-- What a change and a deletion set, beside what a call-off sets (000302).
GRANT UPDATE (delivery_date, quantity, is_deleted) ON procurement.schedule_line TO erp_app;
