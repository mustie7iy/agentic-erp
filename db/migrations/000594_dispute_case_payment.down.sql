-- 000594 reverted: refused while a case names a payment, since the
-- previous version cannot hold it and a down migration loses no data
-- (06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM collections.dispute_case WHERE incoming_payment_id IS NOT NULL) THEN
    RAISE EXCEPTION 'dispute cases name incoming payments; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE collections.dispute_case DROP CONSTRAINT dispute_case_payment_check,
  DROP COLUMN incoming_payment_number, DROP COLUMN incoming_payment_id;
