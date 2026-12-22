-- The previous version knows no approved, rejected or withdrawn report
-- and no report waiting for a request; such a report is the record of a
-- manager's decision, so it is refused rather than changed (06 §6.4: a
-- down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM payables.expense_report WHERE status IN ('approved', 'rejected', 'withdrawn') OR workflow_request_id IS NOT NULL) THEN
    RAISE EXCEPTION 'expense reports approved, rejected, withdrawn or waiting for approval exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE 'payables.expense.approve' IN (permission_a, permission_b);
DELETE FROM identity.role_permission WHERE permission_code = 'payables.expense.approve';
DELETE FROM ref.permission WHERE code = 'payables.expense.approve';
CREATE OR REPLACE FUNCTION payables.check_expense_report_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status NOT IN ('entered', 'submitted') THEN
      RAISE EXCEPTION 'an expense report is entered or submitted first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
    END IF;
    RETURN NEW;
  END IF;
  -- Whose report it is never changes, for the tables' owner too: the
  -- application may not update the column at all.
  IF OLD.status NOT IN ('entered', 'submitted') OR NEW.status <> 'posted'
     OR NEW.submitted_by_employee IS DISTINCT FROM OLD.submitted_by_employee THEN
    RAISE EXCEPTION 'expense report %: only an entered or submitted report changes, only by being posted, and stays whose it was', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE payables.expense_report
  DROP CONSTRAINT expense_report_request_check,
  DROP CONSTRAINT expense_report_submitted_check,
  ADD CONSTRAINT expense_report_submitted_check CHECK (CASE status WHEN 'entered' THEN NOT submitted_by_employee
    WHEN 'submitted' THEN submitted_by_employee ELSE true END),
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check CHECK (status IN ('entered', 'submitted', 'posted')),
  DROP COLUMN workflow_request_id;
