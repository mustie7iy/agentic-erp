-- The revert is refused while a contract's payments are posted by the run,
-- or a run posted a payment: the previous version would read such a
-- contract as one whose lessor's invoice a person posts, and would lose
-- which payments were posted (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM leases.contract WHERE payment_posting <> 'invoice') OR EXISTS (SELECT FROM leases.payment_posting)
     OR EXISTS (SELECT FROM leases.run WHERE payment_count <> 0 OR payment_amount <> 0) THEN
    RAISE EXCEPTION 'lease payments are posted by the run: reverting would lose which payments were posted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE leases.payment_posting;
DROP FUNCTION leases.check_payment_posting();
ALTER TABLE leases.run DROP COLUMN payment_count, DROP COLUMN payment_amount;
REVOKE UPDATE (payment_posting) ON leases.contract FROM erp_app;
ALTER TABLE leases.contract DROP COLUMN payment_posting;
