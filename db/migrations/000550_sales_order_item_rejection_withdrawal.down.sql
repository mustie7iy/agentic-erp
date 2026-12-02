-- The revert is refused while an order item's rejection is withdrawn or
-- a change kept a withdrawal: the previous version would read the item as
-- rejected, keeping no more than what was delivered, and lose who
-- withdrew it, when and why, and the change's kind of change.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item WHERE rejection_withdrawn_in_change IS NOT NULL)
      OR EXISTS (SELECT FROM sales.sales_order_change WHERE jsonb_path_exists(items, '$[*] ? (@.change == "rejection_withdrawn")')) THEN
    RAISE EXCEPTION 'sales orders hold items whose rejection a change withdrew: reverting would drop the withdrawals'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (rejection_withdrawn_in_change, rejection_withdrawn_at, rejection_withdrawn_by, rejection_withdrawn_by_name, rejection_withdrawal_reason)
  ON sales.sales_order_item FROM erp_app;
-- 000541's rule, as it was.
CREATE OR REPLACE FUNCTION sales.check_sales_order_item_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  rejecting CONSTANT boolean := OLD.rejected_in_change IS NULL AND NEW.rejected_in_change IS NOT NULL;
BEGIN
  IF OLD.removed_in_change IS NOT NULL THEN
    RAISE EXCEPTION 'sales order % item %: it is removed, so it changes no more', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_removed_fixed';
  END IF;
  IF OLD.rejected_in_change IS NOT NULL THEN
    RAISE EXCEPTION 'sales order % item %: its rest is rejected, so it changes no more', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejected_fixed';
  END IF;
  IF OLD.billed_quantity <> 0 AND NOT rejecting THEN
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
  IF rejecting AND NOT EXISTS (SELECT FROM sales.sales_order o JOIN sales.sales_order_change c
        ON c.tenant_id = o.tenant_id AND c.sales_order_id = o.id AND c.change_no = o.changes + 1
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND c.change_no = NEW.rejected_in_change) THEN
    RAISE EXCEPTION 'sales order % item %: a rest is rejected with the order''s next change kept, which it names', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejected_kept';
  END IF;
  IF rejecting AND (OLD.delivered_quantity = 0 OR OLD.delivered_quantity >= OLD.quantity OR OLD.in_delivery_quantity <> 0
      OR NEW.quantity <> OLD.delivered_quantity OR NEW.rejected_quantity <> OLD.quantity - OLD.delivered_quantity
      OR NEW.net_amount <> round(OLD.net_amount * OLD.delivered_quantity / OLD.quantity)
      OR NEW.unit_price <> OLD.unit_price OR NEW.price_unit <> OLD.price_unit OR NEW.price_source <> OLD.price_source
      OR NEW.conditions <> OLD.conditions) THEN
    RAISE EXCEPTION 'sales order % item %: a rejection keeps what is delivered, at its value, of an item with something delivered, something open and nothing in delivery',
        OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejected_rest';
  END IF;
  RETURN NEW;
END $$;
DROP TRIGGER sales_order_item_change ON sales.sales_order_item;
CREATE TRIGGER sales_order_item_change
  BEFORE UPDATE OF quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_change, rejected_in_change, rejected_quantity,
    rejection_reason_code, rejection_reason ON sales.sales_order_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_item_change();
ALTER TABLE sales.sales_order_item
  DROP CONSTRAINT sales_order_item_rejection_withdrawal,
  DROP COLUMN rejection_withdrawal_reason,
  DROP COLUMN rejection_withdrawn_by_name,
  DROP COLUMN rejection_withdrawn_by,
  DROP COLUMN rejection_withdrawn_at,
  DROP COLUMN rejection_withdrawn_in_change;
