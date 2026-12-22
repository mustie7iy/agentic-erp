-- A report its employee submitted is approved before it is posted
-- (ADR-0074 As built V111b): it waits `submitted` for its approval
-- request (object type expense_report), named in workflow_request_id,
-- and becomes `approved`, `rejected` or `withdrawn` as the request
-- completes; a company whose approval tiers ask no step for its amount
-- has it created `approved`. Only an entered or an approved report is
-- posted.
ALTER TABLE payables.expense_report
  ADD COLUMN workflow_request_id uuid,  -- workflow context
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check
    CHECK (status IN ('entered', 'submitted', 'approved', 'rejected', 'withdrawn', 'posted')) NOT VALID,
  -- Only an entered report is an accountant's; every other status but
  -- posted is the employee's.
  DROP CONSTRAINT expense_report_submitted_check,
  ADD CONSTRAINT expense_report_submitted_check CHECK (CASE status WHEN 'entered' THEN NOT submitted_by_employee
    WHEN 'posted' THEN true ELSE submitted_by_employee END) NOT VALID,
  -- A report waiting for its approval names the request it waits for.
  ADD CONSTRAINT expense_report_request_check CHECK (status <> 'submitted' OR workflow_request_id IS NOT NULL) NOT VALID;

-- 000599's rule, widened: a report is entered, submitted or approved
-- first; an entered or approved one is posted once; a submitted one is
-- approved, rejected or withdrawn once; nothing else changes it, and it
-- stays whose it was and names the request it was created with.
CREATE OR REPLACE FUNCTION payables.check_expense_report_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status NOT IN ('entered', 'submitted', 'approved') THEN
      RAISE EXCEPTION 'an expense report is entered, submitted or approved first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
    END IF;
    RETURN NEW;
  END IF;
  IF NOT ((OLD.status IN ('entered', 'approved') AND NEW.status = 'posted')
          OR (OLD.status = 'submitted' AND NEW.status IN ('approved', 'rejected', 'withdrawn')))
     OR NEW.submitted_by_employee IS DISTINCT FROM OLD.submitted_by_employee
     OR NEW.workflow_request_id IS DISTINCT FROM OLD.workflow_request_id THEN
    RAISE EXCEPTION 'expense report %: an entered or approved report is posted, a submitted one approved, rejected or withdrawn, once; nothing else changes, and it stays whose it was', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
  END IF;
  RETURN NEW;
END $$;

-- Approving an employee's expense report (approvals.ExpenseReport): an
-- approval permission, which agents never hold (ADR-0010).
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('payables.expense.approve', 'Approve or reject expense reports employees submitted', true);
