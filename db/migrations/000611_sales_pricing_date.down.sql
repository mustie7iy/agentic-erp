-- Reverses 000611. A down migration loses no data (06 §6.4): the revert
-- is refused while a quotation or a sales order keeps a pricing date
-- (pricing_dates_kept), which would go with the columns while the items
-- keep the prices a repricing gave them, so a later change would price
-- them on the document's own date again. The up back-filled nothing:
-- null, the document's own date, is the value every earlier row has.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.quotation WHERE pricing_date IS NOT NULL)
      OR EXISTS (SELECT FROM sales.sales_order WHERE pricing_date IS NOT NULL) THEN
    RAISE EXCEPTION 'documents keep pricing dates: reverting 000611 would lose them (pricing_dates_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'pricing_dates_kept';
  END IF;
END $$;
DROP TRIGGER sales_order_pricing_date_kept ON sales.sales_order;
DROP TRIGGER quotation_pricing_date_kept ON sales.quotation;
DROP FUNCTION sales.check_sales_order_pricing_date_kept();
DROP FUNCTION sales.check_quotation_pricing_date_kept();
ALTER TABLE sales.sales_order DROP COLUMN pricing_date;
ALTER TABLE sales.quotation DROP COLUMN pricing_date;
