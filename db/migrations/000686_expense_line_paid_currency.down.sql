-- The previous version knows no line paid in another currency: what the
-- employee spent in it and the rate it was converted at are the record of
-- the claim, so a database that holds such a line is refused rather than
-- stripped of them (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM payables.expense_report_line WHERE paid_currency IS NOT NULL) THEN
    RAISE EXCEPTION 'expense report lines paid in another currency exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE payables.expense_report_line
  DROP CONSTRAINT expense_report_line_paid,
  DROP COLUMN exchange_rate,
  DROP COLUMN paid_currency,
  DROP COLUMN paid_amount;
