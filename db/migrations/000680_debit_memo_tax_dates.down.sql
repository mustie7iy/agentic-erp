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
REVOKE UPDATE (original_supply_date, tax_rate_date, tax_reporting_period) ON sales.credit_memo_request FROM erp_app;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_tax_dates,
  DROP COLUMN tax_reporting_period,
  DROP COLUMN tax_rate_date,
  DROP COLUMN original_supply_date;
