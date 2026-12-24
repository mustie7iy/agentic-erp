-- The previous version neither reads nor writes expense employees nor
-- submitted reports, but an assignment is the record of who submitted as
-- an employee and a submitted report the employee's claim, so either is
-- refused rather than dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM payables.expense_employee) OR EXISTS (SELECT FROM payables.expense_report WHERE submitted_by_employee) THEN
    RAISE EXCEPTION 'expense employees or reports submitted by employees exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a IN ('payables.expense.submit', 'payables.expense.employee.assign')
  OR permission_b IN ('payables.expense.submit', 'payables.expense.employee.assign');
DELETE FROM identity.role_permission WHERE permission_code IN ('payables.expense.submit', 'payables.expense.employee.assign');
DELETE FROM ref.permission WHERE code IN ('payables.expense.submit', 'payables.expense.employee.assign');
CREATE OR REPLACE FUNCTION payables.check_expense_report_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'entered' THEN
      RAISE EXCEPTION 'an expense report is entered first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.status <> 'entered' OR NEW.status <> 'posted' THEN
    RAISE EXCEPTION 'expense report %: only an entered report changes, and only by being posted', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE payables.expense_report
  DROP CONSTRAINT expense_report_submitted_check,
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check CHECK (status IN ('entered', 'posted')),
  DROP COLUMN submitted_by_employee;
DROP TABLE payables.expense_employee;
DROP FUNCTION payables.check_expense_employee_change();
