-- Reverts 000674. An item that asks for its own delivery date is refused
-- rather than dropped (06 §6.4: a down migration loses no data): the
-- previous version would check, schedule and deliver it on its order's
-- date. A change that changed an item's date keeps it in its items' JSON,
-- which the previous version reads without the date's keys.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item WHERE requested_delivery_date IS NOT NULL) THEN
    RAISE EXCEPTION 'sales order items ask for their own delivery date: reverting would drop it'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (requested_delivery_date) ON sales.sales_order_item FROM erp_app;
DROP TRIGGER sales_order_item_requested_delivery ON sales.sales_order_item;
DROP FUNCTION sales.check_sales_order_item_requested_delivery();
ALTER TABLE sales.sales_order_item DROP COLUMN requested_delivery_date;
