-- 000680 reverted. Refused while a request names its tax dates: the
-- previous version cannot hold them (a down migration loses no data, 06
-- §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.credit_memo_request WHERE tax_rate_date IS NOT NULL OR original_supply_date IS NOT NULL) THEN
    RAISE EXCEPTION 'debit memo requests name their tax dates: 000680 cannot be reverted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- check_credit_memo_request_change as 000668 made it.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' AND NEW.status = 'posted' THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'posted' AND NEW.status = 'cancelled'
      AND (NEW.posting_date, NEW.customer_invoice_id, NEW.customer_invoice_number, NEW.journal_entry_year, NEW.journal_entry_id)
        IS NOT DISTINCT FROM (OLD.posting_date, OLD.customer_invoice_id, OLD.customer_invoice_number, OLD.journal_entry_year, OLD.journal_entry_id) THEN
    RETURN NEW;
  END IF;
  IF OLD.status <> 'open' OR NEW.status NOT IN ('approved', 'rejected') THEN
    RAISE EXCEPTION 'credit memo request %: only an open one changes, by being approved or rejected, an approved one by being posted and a posted one by being cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_decided_once';
  END IF;
  RETURN NEW;
END $$;
REVOKE UPDATE (original_supply_date, tax_rate_date, tax_reporting_period) ON sales.credit_memo_request FROM erp_app;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_tax_dates,
  DROP COLUMN tax_reporting_period,
  DROP COLUMN tax_rate_date,
  DROP COLUMN original_supply_date;
