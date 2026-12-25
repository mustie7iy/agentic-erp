-- The revert is refused while a run is posted, superseded or reversed:
-- the previous version cannot hold them (06 §6.4: a down migration loses
-- no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.credit_loss_posting) THEN
    RAISE EXCEPTION 'credit loss runs are posted; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
UPDATE ref.permission SET description = 'Set the provision matrix for expected credit losses and compute allowance runs'
  WHERE code = 'receivables.credit_loss.write';
DROP TRIGGER credit_loss_run_status ON receivables.credit_loss_run;
DROP FUNCTION receivables.check_credit_loss_run_status();
DROP TABLE receivables.credit_loss_reversal;
DROP FUNCTION receivables.check_credit_loss_reversal();
DROP TABLE receivables.credit_loss_posting;
DROP FUNCTION receivables.check_credit_loss_posting();
DROP FUNCTION receivables.check_credit_loss_run_moved();
DROP INDEX receivables.credit_loss_run_in_force;
ALTER TABLE receivables.credit_loss_run DROP CONSTRAINT credit_loss_run_status_check;
ALTER TABLE receivables.credit_loss_run ADD CONSTRAINT credit_loss_run_status_check CHECK (status IN ('computed'));
