-- Validate 000672's checks (V302): every request is a credit memo
-- request or a debit memo request, a debit memo request for no returns
-- order.
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_kind;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_debit;
