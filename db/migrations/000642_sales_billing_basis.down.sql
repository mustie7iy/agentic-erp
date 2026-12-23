-- An item billed as ordered, which the previous version reads as billed
-- by delivery, and whose billed quantity may exceed what is delivered,
-- is refused rather than dropped (06 §6.4: a down migration loses no
-- data). The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.quotation_item WHERE billing_basis <> 'delivery')
      OR EXISTS (SELECT FROM sales.sales_order_item WHERE billing_basis <> 'delivery') THEN
    RAISE EXCEPTION 'quotation or sales order items are billed as ordered; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER sales_order_cancelled_unbilled ON sales.sales_order;
DROP FUNCTION sales.check_sales_order_cancelled_unbilled();
-- 000291's rule: every item is billed by delivery again.
ALTER TABLE sales.sales_order_item
  DROP CONSTRAINT sales_order_item_quantities,
  ADD CONSTRAINT sales_order_item_quantities CHECK (billed_quantity >= 0 AND billed_quantity <= delivered_quantity AND delivered_quantity <= quantity),
  DROP COLUMN billing_basis;
ALTER TABLE sales.quotation_item DROP COLUMN billing_basis;
