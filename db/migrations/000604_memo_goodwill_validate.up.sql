-- Validates what 000603 added NOT VALID (06 §6.4).
ALTER TABLE ledger.account_determination VALIDATE CONSTRAINT account_determination_key_check;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_credit_tax;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_event_date;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_tax_document_deadline;
