-- Validates the checks 000527 added NOT VALID (06 §6.4).
ALTER TABLE sales.sales_order VALIDATE CONSTRAINT sales_order_credit_block_check;
ALTER TABLE sales.sales_order VALIDATE CONSTRAINT sales_order_credit_rejected;
ALTER TABLE sales.sales_order VALIDATE CONSTRAINT sales_order_credit_block_record;
