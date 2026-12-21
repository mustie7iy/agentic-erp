-- Reverses 000592: the documents' pricing dates go; their items keep the
-- prices a repricing gave them, and a later change prices them on the
-- document's date again.
DROP TRIGGER sales_order_pricing_date_kept ON sales.sales_order;
DROP TRIGGER quotation_pricing_date_kept ON sales.quotation;
DROP FUNCTION sales.check_sales_order_pricing_date_kept();
DROP FUNCTION sales.check_quotation_pricing_date_kept();
ALTER TABLE sales.sales_order DROP COLUMN pricing_date;
ALTER TABLE sales.quotation DROP COLUMN pricing_date;
