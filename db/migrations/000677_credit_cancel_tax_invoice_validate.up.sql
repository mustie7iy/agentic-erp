-- Validates what 000676 added NOT VALID (06 §6.4).
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_cancellation_invoice;
ALTER TABLE receivables.customer_invoice VALIDATE CONSTRAINT customer_invoice_reference_on_credit;
