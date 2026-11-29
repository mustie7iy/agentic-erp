-- Order items confirmed in part on a later date than asked for, which the
-- previous version cannot hold (it would deliver that part at once), are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
-- Otherwise the down drops what 000509 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item WHERE lead_time_later) THEN
    RAISE EXCEPTION 'sales order items are confirmed in part on a later date than asked for; the previous version cannot hold it' USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (lead_time_later) ON sales.sales_order_item FROM erp_app;
ALTER TABLE sales.sales_order_item
  DROP CONSTRAINT sales_order_item_lead_time_later,
  DROP COLUMN lead_time_later;
