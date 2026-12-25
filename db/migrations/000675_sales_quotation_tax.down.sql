-- Reverts 000675. A quotation that shows its tax is refused rather than
-- dropped (06 §6.4: a down migration loses no data): the tax the customer
-- was given would be lost, and the previous version cannot calculate it
-- again as it was.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.quotation WHERE tax_amount IS NOT NULL) THEN
    RAISE EXCEPTION 'quotations show their tax: reverting would drop it'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (tax_amount, tax_revision) ON sales.quotation FROM erp_app;
CREATE OR REPLACE FUNCTION sales.check_quotation_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'open' AND NEW.status IN ('accepted', 'rejected') AND NEW.revision = OLD.revision
      AND NEW.net_amount = OLD.net_amount AND NEW.valid_until = OLD.valid_until THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'open' AND NEW.status = 'open' AND NEW.revision = OLD.revision + 1
      AND EXISTS (SELECT FROM sales.quotation_revision r
        WHERE r.tenant_id = NEW.tenant_id AND r.quotation_id = NEW.id AND r.revision = NEW.revision) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'quotation %: only an open quotation changes, by being accepted or rejected, or by a revision kept', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_answered_once';
END $$;
ALTER TABLE sales.quotation DROP COLUMN tax_revision, DROP COLUMN tax_amount;
