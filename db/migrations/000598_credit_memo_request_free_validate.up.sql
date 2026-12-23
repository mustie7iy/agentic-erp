-- Validate what 000597 added NOT VALID (06 §6.4: expand, then validate):
-- every request names a billing document with its sales order, and every
-- item a billing item of its request, until 000597's version writes one
-- without.
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_currency_fkey;
ALTER TABLE sales.credit_memo_request VALIDATE CONSTRAINT credit_memo_request_document;
ALTER TABLE sales.credit_memo_request_item VALIDATE CONSTRAINT credit_memo_request_item_request_id_fkey;
ALTER TABLE sales.credit_memo_request_item VALIDATE CONSTRAINT credit_memo_request_item_basis;
