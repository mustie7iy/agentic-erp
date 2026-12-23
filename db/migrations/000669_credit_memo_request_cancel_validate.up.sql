-- Validates what 000668 added NOT VALID (06 §6.4).
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_status_check;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_posted;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_cancelled;
ALTER TABLE receivables.customer_invoice VALIDATE CONSTRAINT customer_invoice_reversed;
