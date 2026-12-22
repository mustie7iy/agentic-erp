-- 000601's rules, validated apart so their scan takes no lock that
-- blocks writes (06 §6.4).
ALTER TABLE payables.expense_report VALIDATE CONSTRAINT expense_report_status_check;
ALTER TABLE payables.expense_report VALIDATE CONSTRAINT expense_report_submitted_check;
ALTER TABLE payables.expense_report VALIDATE CONSTRAINT expense_report_request_check;
