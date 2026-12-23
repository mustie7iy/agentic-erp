-- Reverts 000637. An order blocked for delivery, or a change that set or
-- removed a block, is refused rather than dropped (06 §6.4: a down
-- migration loses no data): the previous version would deliver the order
-- and knows no block in the changes it lists.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order WHERE delivery_block_code IS NOT NULL)
      OR EXISTS (SELECT FROM sales.sales_order_change WHERE delivery_block_changed) THEN
    RAISE EXCEPTION 'sales orders are blocked for delivery, or changes set or removed a delivery block: reverting would drop them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP INDEX sales.sales_order_delivery_blocked;
-- The delivery's trigger as 000300 made it.
CREATE OR REPLACE FUNCTION sales.record_delivery() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
  UPDATE sales.sales_order SET version = version + 1, updated_by = NEW.created_by
  WHERE tenant_id = NEW.tenant_id AND id = NEW.sales_order_id AND status = 'confirmed' AND credit_block <> 'blocked';
  IF NOT FOUND THEN
    RAISE EXCEPTION 'delivery %: its sales order is not confirmed, or is blocked for credit', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'delivery_order_confirmed';
  END IF;
  RETURN NULL;
END $$;
REVOKE UPDATE (delivery_block_code, delivery_block) ON sales.sales_order FROM erp_app;
DROP TRIGGER sales_order_delivery_block_changed ON sales.sales_order;
DROP FUNCTION sales.check_sales_order_delivery_block();
ALTER TABLE sales.sales_order_change
  DROP CONSTRAINT sales_order_change_delivery_block,
  DROP COLUMN delivery_block_after,
  DROP COLUMN delivery_block_code_after,
  DROP COLUMN delivery_block_before,
  DROP COLUMN delivery_block_code_before,
  DROP COLUMN delivery_block_changed;
ALTER TABLE sales.sales_order
  DROP CONSTRAINT sales_order_delivery_block,
  DROP COLUMN delivery_block,
  DROP COLUMN delivery_block_code;
