-- The revert is refused while a company has a credit loss matrix or a run:
-- the previous version cannot hold them (06 §6.4: a down migration loses
-- no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.credit_loss_matrix) OR EXISTS (SELECT FROM receivables.credit_loss_run) THEN
    RAISE EXCEPTION 'credit loss matrices or runs exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'receivables.credit_loss.write' OR permission_b = 'receivables.credit_loss.write';
DELETE FROM identity.role_permission WHERE permission_code = 'receivables.credit_loss.write';
DELETE FROM ref.permission WHERE code = 'receivables.credit_loss.write';
DROP TABLE receivables.credit_loss_run_line;
DROP TABLE receivables.credit_loss_run;
DROP TABLE receivables.credit_loss_group_customer;
DROP TABLE receivables.credit_loss_group;
DROP TABLE receivables.credit_loss_matrix;
DROP FUNCTION receivables.check_credit_loss_run_totals();
DROP FUNCTION receivables.check_credit_loss_run_change();
DROP FUNCTION receivables.check_credit_loss_group();
DROP FUNCTION receivables.check_credit_loss_matrix_change();
DROP FUNCTION receivables.loss_rates_valid(numeric[]);
DROP FUNCTION receivables.loss_aging_days_valid(integer[]);
