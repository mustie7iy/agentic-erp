-- The revert is refused while an order item's rest is rejected or a
-- change kept a rejection: the previous version would read the item's
-- quantity as all that was ordered and lose the rest, its reason and the
-- change's kind of change.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item WHERE rejected_in_change IS NOT NULL)
      OR EXISTS (SELECT FROM sales.sales_order_change WHERE jsonb_path_exists(items, '$[*] ? (@.change == "rejected")')) THEN
    RAISE EXCEPTION 'sales orders hold items whose rest a change rejected: reverting would drop the rejections'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (rejected_in_change, rejected_quantity, rejection_reason_code, rejection_reason) ON sales.sales_order_item FROM erp_app;
DROP TRIGGER sales_order_item_change ON sales.sales_order_item;
CREATE OR REPLACE FUNCTION sales.check_sales_order_item_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.removed_in_change IS NOT NULL THEN
    RAISE EXCEPTION 'sales order % item %: it is removed, so it changes no more', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_removed_fixed';
  END IF;
  IF OLD.billed_quantity <> 0 THEN
    RAISE EXCEPTION 'sales order % item %: something of it is billed, so its quantity and price stay', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_billed_fixed';
  END IF;
  IF NOT EXISTS (SELECT FROM sales.sales_order o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND o.status IN ('draft', 'confirmed')) THEN
    RAISE EXCEPTION 'sales order % item %: the order is cancelled', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_order_open';
  END IF;
  IF NEW.removed_in_change IS NOT NULL AND NOT EXISTS (SELECT FROM sales.sales_order o JOIN sales.sales_order_change c
        ON c.tenant_id = o.tenant_id AND c.sales_order_id = o.id AND c.change_no = o.changes + 1
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND c.change_no = NEW.removed_in_change) THEN
    RAISE EXCEPTION 'sales order % item %: an item is removed with the order''s next change kept, which it names', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_removed_kept';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER sales_order_item_change
  BEFORE UPDATE OF quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_change ON sales.sales_order_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_item_change();
ALTER TABLE sales.sales_order_item
  DROP CONSTRAINT sales_order_item_rejection,
  DROP COLUMN rejection_reason,
  DROP COLUMN rejection_reason_code,
  DROP COLUMN rejected_quantity,
  DROP COLUMN rejected_in_change;
