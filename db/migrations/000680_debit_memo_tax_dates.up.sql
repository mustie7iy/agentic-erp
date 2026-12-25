-- A debit memo request's tax dates under the company's memo rules (V302b;
-- ADR-0067 As built V302b; 03-data-model §3.29): the product owner's
-- direction of 2026-12-23, to be confirmed by the tax adviser. Once posted
-- such a request records the original supply's date (its billing
-- document's posting date; none for a new supply), the date its tax codes'
-- rates were read on and the month whose return reports it; its document
-- date is its posting date.
--
-- Expand (06 §6.4): three nullable columns with their check, NOT VALID,
-- reading no row under the lock (no request names them yet), which 000681
-- validates; the update grant posting needs; and the change rule keeping,
-- when a posted request is cancelled, what it posted with: these three
-- and 000678's tax_document_deadline beside 000668's columns. The
-- previous version neither reads nor writes them.
ALTER TABLE sales.credit_memo_request
  ADD COLUMN original_supply_date date,
  ADD COLUMN tax_rate_date date,
  ADD COLUMN tax_reporting_period text CHECK (tax_reporting_period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  -- A posted debit memo request's, the rate date and period together, an
  -- original supply's date only with them and never after the rate date.
  ADD CONSTRAINT credit_memo_request_tax_dates CHECK (
    (tax_rate_date IS NULL) = (tax_reporting_period IS NULL)
    AND (original_supply_date IS NULL OR tax_rate_date IS NOT NULL)
    AND (tax_rate_date IS NULL OR (kind = 'debit_memo' AND status IN ('posted', 'cancelled')))
    AND (original_supply_date IS NULL OR original_supply_date <= tax_rate_date)) NOT VALID;
GRANT UPDATE (original_supply_date, tax_rate_date, tax_reporting_period) ON sales.credit_memo_request TO erp_app;

-- check_credit_memo_request_change as 000668 made it, a cancellation keeping
-- the tax dates and the tax document's due date posting recorded too.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' AND NEW.status = 'posted' THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'posted' AND NEW.status = 'cancelled'
      AND (NEW.posting_date, NEW.customer_invoice_id, NEW.customer_invoice_number, NEW.journal_entry_year, NEW.journal_entry_id,
           NEW.tax_document_deadline, NEW.original_supply_date, NEW.tax_rate_date, NEW.tax_reporting_period)
        IS NOT DISTINCT FROM (OLD.posting_date, OLD.customer_invoice_id, OLD.customer_invoice_number, OLD.journal_entry_year, OLD.journal_entry_id,
           OLD.tax_document_deadline, OLD.original_supply_date, OLD.tax_rate_date, OLD.tax_reporting_period) THEN
    RETURN NEW;
  END IF;
  IF OLD.status <> 'open' OR NEW.status NOT IN ('approved', 'rejected') THEN
    RAISE EXCEPTION 'credit memo request %: only an open one changes, by being approved or rejected, an approved one by being posted and a posted one by being cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_decided_once';
  END IF;
  RETURN NEW;
END $$;
