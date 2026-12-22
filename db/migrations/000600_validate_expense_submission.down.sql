-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000599's state by adding them back NOT VALID.
ALTER TABLE payables.expense_report
  DROP CONSTRAINT expense_report_submitted_check,
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check CHECK (status IN ('entered', 'submitted', 'posted')) NOT VALID,
  ADD CONSTRAINT expense_report_submitted_check CHECK (CASE status WHEN 'entered' THEN NOT submitted_by_employee
    WHEN 'submitted' THEN submitted_by_employee ELSE true END) NOT VALID;
