-- The previous version has no clearings of customer down payments: a
-- clearing kept would leave its entry without the record that explains it.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.down_payment_clearing) THEN
    RAISE EXCEPTION 'customer down payment clearings exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE receivables.down_payment_clearing;
DROP FUNCTION receivables.check_down_payment_clearing();
