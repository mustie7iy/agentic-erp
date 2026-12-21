-- Reverses 000593: the item rule as 000550 made it, under which a
-- rejection and its withdrawal leave an item's conditions as they are.
-- The revert is refused while an item's rest is rejected with its
-- conditions shared and the rejection not withdrawn: the previous
-- version's withdrawal would give the item back its net value with only
-- the shares of its conditions.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item i JOIN sales.sales_order_change c
        ON c.tenant_id = i.tenant_id AND c.sales_order_id = i.sales_order_id AND c.change_no = i.rejected_in_change
      CROSS JOIN LATERAL jsonb_array_elements(c.items) e
      WHERE i.rejection_withdrawn_in_change IS NULL AND e->>'change' = 'rejected' AND (e->>'item_no')::int = i.item_no AND e ? 'conditions_before') THEN
    RAISE EXCEPTION 'sales orders hold items whose rest is rejected with their conditions shared: reverting would lose what a withdrawal gives back'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000550's rule, as it was.
CREATE OR REPLACE FUNCTION sales.check_sales_order_item_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  rejecting CONSTANT boolean := OLD.rejected_in_change IS NULL AND NEW.rejected_in_change IS NOT NULL;
  withdrawing CONSTANT boolean := OLD.rejection_withdrawn_in_change IS NULL AND NEW.rejection_withdrawn_in_change IS NOT NULL;
  rejection jsonb;
BEGIN
  IF OLD.removed_in_change IS NOT NULL THEN
    RAISE EXCEPTION 'sales order % item %: it is removed, so it changes no more', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_removed_fixed';
  END IF;
  IF OLD.rejected_in_change IS NOT NULL AND OLD.rejection_withdrawn_in_change IS NULL AND NOT withdrawing THEN
    RAISE EXCEPTION 'sales order % item %: its rest is rejected, so it changes no more', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejected_fixed';
  END IF;
  IF OLD.rejected_in_change IS NOT NULL AND ROW(NEW.rejected_in_change, NEW.rejected_quantity, NEW.rejection_reason_code, NEW.rejection_reason)
        IS DISTINCT FROM ROW(OLD.rejected_in_change, OLD.rejected_quantity, OLD.rejection_reason_code, OLD.rejection_reason)
      OR OLD.rejection_withdrawn_in_change IS NOT NULL AND ROW(NEW.rejection_withdrawn_in_change, NEW.rejection_withdrawn_at, NEW.rejection_withdrawn_by,
        NEW.rejection_withdrawn_by_name, NEW.rejection_withdrawal_reason) IS DISTINCT FROM ROW(OLD.rejection_withdrawn_in_change, OLD.rejection_withdrawn_at,
        OLD.rejection_withdrawn_by, OLD.rejection_withdrawn_by_name, OLD.rejection_withdrawal_reason) THEN
    RAISE EXCEPTION 'sales order % item %: a rejection and its withdrawal stay as they were made', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejection_kept';
  END IF;
  IF OLD.billed_quantity <> 0 AND NOT rejecting AND NOT withdrawing THEN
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
  IF withdrawing AND NOT EXISTS (SELECT FROM sales.sales_order o JOIN sales.sales_order_change c
        ON c.tenant_id = o.tenant_id AND c.sales_order_id = o.id AND c.change_no = o.changes + 1
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND c.change_no = NEW.rejection_withdrawn_in_change) THEN
    RAISE EXCEPTION 'sales order % item %: a rejection is withdrawn with the order''s next change kept, which it names', OLD.sales_order_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejection_withdrawn_kept';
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
  IF withdrawing THEN
    -- The entry the rejection's change kept of the item, written once (sales_order_change_immutable); none when nothing is rejected.
    SELECT e INTO rejection FROM sales.sales_order_change c CROSS JOIN LATERAL jsonb_array_elements(c.items) e
      WHERE c.tenant_id = OLD.tenant_id AND c.sales_order_id = OLD.sales_order_id AND c.change_no = OLD.rejected_in_change
        AND e->>'change' = 'rejected' AND (e->>'item_no')::int = OLD.item_no;
    IF rejection IS NULL OR OLD.quantity <> (rejection->>'quantity_after')::numeric OR OLD.net_amount <> (rejection->>'net_amount_after')::bigint
        OR OLD.unit_price <> (rejection->>'unit_price_after')::bigint OR OLD.price_unit <> (rejection->>'price_unit_after')::int
        OR NEW.quantity <> (rejection->>'quantity_before')::numeric OR NEW.net_amount <> (rejection->>'net_amount_before')::bigint
        OR NEW.unit_price <> OLD.unit_price OR NEW.price_unit <> OLD.price_unit OR NEW.price_source <> OLD.price_source
        OR NEW.conditions <> OLD.conditions THEN
      RAISE EXCEPTION 'sales order % item %: a withdrawal gives back the quantity and net value its rejection kept as before, to an item as the rejection left it',
          OLD.sales_order_id, OLD.item_no
        USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejection_withdrawn_figures';
    END IF;
  END IF;
  RETURN NEW;
END $$;
DROP FUNCTION sales.conditions_shared(jsonb, jsonb, numeric, numeric, bigint);
