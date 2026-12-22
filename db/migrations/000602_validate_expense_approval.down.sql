-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000601's state by adding them back NOT VALID.
ALTER TABLE payables.expense_report
  DROP CONSTRAINT expense_report_request_check,
  DROP CONSTRAINT expense_report_submitted_check,
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check
    CHECK (status IN ('entered', 'submitted', 'approved', 'rejected', 'withdrawn', 'posted')) NOT VALID,
  ADD CONSTRAINT expense_report_submitted_check CHECK (CASE status WHEN 'entered' THEN NOT submitted_by_employee
    WHEN 'posted' THEN true ELSE submitted_by_employee END) NOT VALID,
  ADD CONSTRAINT expense_report_request_check CHECK (status <> 'submitted' OR workflow_request_id IS NOT NULL) NOT VALID;
