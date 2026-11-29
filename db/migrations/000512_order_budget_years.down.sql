-- Annual budgets, which the previous version cannot hold, are refused
-- rather than dropped (06 §6.4: a down migration loses no data): the
-- previous version would check postings against the overall budget alone
-- and show no year's values.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.order_budget_year) THEN
    RAISE EXCEPTION 'annual budgets of internal orders exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE controlling.order_budget_year;
DROP FUNCTION controlling.check_order_budget_years();
