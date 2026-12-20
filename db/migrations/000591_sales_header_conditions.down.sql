-- Reverses 000591: the documents' header conditions go; their items keep
-- the conditions they were applied as.
ALTER TABLE sales.sales_order DROP COLUMN header_conditions;
ALTER TABLE sales.quotation DROP COLUMN header_conditions;
