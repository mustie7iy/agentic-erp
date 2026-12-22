-- Reverts 000600. Sales data or an order with a rule other than allowed is
-- refused rather than dropped (06 §6.4: a down migration loses no data):
-- the previous version would deliver such an order in parts.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.customer_sales_data WHERE partial_delivery <> 'allowed')
      OR EXISTS (SELECT FROM sales.sales_order WHERE partial_delivery <> 'allowed') THEN
    RAISE EXCEPTION 'customers or sales orders have a partial delivery rule other than allowed: reverting would drop it'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE sales.sales_order DROP COLUMN partial_delivery;
REVOKE UPDATE (partial_delivery) ON sales.customer_sales_data FROM erp_app;
ALTER TABLE sales.customer_sales_data DROP COLUMN partial_delivery;
