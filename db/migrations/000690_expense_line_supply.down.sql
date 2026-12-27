-- The previous version knows no country, region or date of supply and no
-- receipt tax on an expense line: a foreign supply's line carries no tax
-- code because of its country, a date of supply is the date its tax was
-- calculated on, and a receipt's tax is what the line posts. A database
-- that holds any of them is refused rather than stripped of them (06
-- §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM payables.expense_report_line WHERE supply_country IS NOT NULL OR supply_region IS NOT NULL OR supply_date IS NOT NULL
      OR receipt_tax_currency IS NOT NULL) THEN
    RAISE EXCEPTION 'expense report lines naming a country, region or date of supply or a receipt''s tax exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE payables.expense_report_line
  DROP CONSTRAINT expense_report_line_receipt_tax,
  DROP CONSTRAINT expense_report_line_supply_region,
  DROP COLUMN receipt_tax_amounts,
  DROP COLUMN receipt_tax_components,
  DROP COLUMN receipt_tax_currency,
  DROP COLUMN supply_date,
  DROP COLUMN supply_country,
  DROP COLUMN supply_region;
