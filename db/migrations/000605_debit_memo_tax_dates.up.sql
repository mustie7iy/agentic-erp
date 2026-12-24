-- A debit memo request's tax dates under the company's memo rules (V302b;
-- ADR-0067 As built V302b; 03-data-model §3.29): the product owner's
-- direction of 2026-12-23, to be confirmed by the tax adviser. Once posted
-- such a request records the original supply's date (its billing
-- document's posting date; none for a new supply), the date its tax codes'
-- rates were read on and the month whose return reports it; its document
-- date is its posting date.
--
-- Expand (06 §6.4): three nullable columns with their check, NOT VALID,
-- reading no row under the lock (no request names them yet), which 000606
-- validates; the update grant posting needs. The previous version neither
-- reads nor writes them.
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
