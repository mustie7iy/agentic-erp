-- Original changes and fiscal years' supplements and returns, which the
-- previous version cannot hold, are refused rather than dropped (06 §6.4:
-- a down migration loses no data): it would read a year's supplement as
-- the overall budget's and refuse the kind `original`.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.order_budget_change WHERE kind = 'original' OR fiscal_year IS NOT NULL) THEN
    RAISE EXCEPTION 'original budget changes or fiscal years'' supplements or returns of internal orders exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- The kinds go back to 000357's, validated.
ALTER TABLE controlling.order_budget_change
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return')),
  DROP CONSTRAINT order_budget_change_year_kind,
  DROP CONSTRAINT order_budget_change_fiscal_year,
  DROP COLUMN fiscal_year;
