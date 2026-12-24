-- A list price converted into a sales document's currency (V274;
-- ADR-0067 As built V274; 03-data-model §3.29). An item of a quotation or
-- a sales order priced from a record in its company's currency, the
-- document being in another, keeps how the price was converted: the
-- record's currency, its minor-unit digits and unit price, the rate type,
-- the rate and the day it is valid from; null for an item priced in the
-- document's currency or with an entered price. Kept with the item's
-- price: a change sets it as it sets the price, a rejection and a
-- withdrawal leave it as they leave the price.
--
-- Expand only (06 §6.4): nullable columns the previous version neither
-- reads nor writes, and the item rule replaced by one that answers its
-- updates as before.
ALTER TABLE sales.quotation_item
  ADD COLUMN price_conversion jsonb CONSTRAINT quotation_item_price_conversion CHECK (
    price_conversion IS NULL OR jsonb_typeof(price_conversion) = 'object' AND price_source = 'price_list');
ALTER TABLE sales.sales_order_item
  ADD COLUMN price_conversion jsonb CONSTRAINT sales_order_item_price_conversion CHECK (
    price_conversion IS NULL OR jsonb_typeof(price_conversion) = 'object' AND price_source = 'price_list');
GRANT UPDATE (price_conversion) ON sales.quotation_item TO erp_app;
GRANT UPDATE (price_conversion) ON sales.sales_order_item TO erp_app;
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
  IF rejecting THEN
    -- The entry the rejection's change keeps of the item (the change is
    -- kept first: sales_order_item_rejected_kept); one the previous
    -- version kept has no conditions_before.
    SELECT e INTO rejection FROM sales.sales_order_change c CROSS JOIN LATERAL jsonb_array_elements(c.items) e
      WHERE c.tenant_id = NEW.tenant_id AND c.sales_order_id = NEW.sales_order_id AND c.change_no = NEW.rejected_in_change
        AND e->>'change' = 'rejected' AND (e->>'item_no')::int = NEW.item_no;
  END IF;
  IF rejecting AND (OLD.delivered_quantity = 0 OR OLD.delivered_quantity >= OLD.quantity OR OLD.in_delivery_quantity <> 0
      OR NEW.quantity <> OLD.delivered_quantity OR NEW.rejected_quantity <> OLD.quantity - OLD.delivered_quantity
      OR NEW.net_amount <> round(OLD.net_amount * OLD.delivered_quantity / OLD.quantity)
      OR NEW.unit_price <> OLD.unit_price OR NEW.price_unit <> OLD.price_unit OR NEW.price_source <> OLD.price_source
      OR NOT CASE WHEN rejection ? 'conditions_before'
        THEN rejection->'conditions_before' = OLD.conditions
          AND sales.conditions_shared(OLD.conditions, NEW.conditions, OLD.delivered_quantity, OLD.quantity, NEW.net_amount)
        ELSE NEW.conditions = OLD.conditions END
      OR NEW.price_conversion IS DISTINCT FROM OLD.price_conversion) THEN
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
        OR NEW.conditions <> coalesce(rejection->'conditions_before', OLD.conditions)
        OR NEW.price_conversion IS DISTINCT FROM OLD.price_conversion THEN
      RAISE EXCEPTION 'sales order % item %: a withdrawal gives back the quantity and net value its rejection kept as before, to an item as the rejection left it',
          OLD.sales_order_id, OLD.item_no
        USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_rejection_withdrawn_figures';
    END IF;
  END IF;
  RETURN NEW;
END $$;
DROP TRIGGER sales_order_item_change ON sales.sales_order_item;
CREATE TRIGGER sales_order_item_change
  BEFORE UPDATE OF quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_change, rejected_in_change, rejected_quantity,
    rejection_reason_code, rejection_reason, rejection_withdrawn_in_change, rejection_withdrawn_at, rejection_withdrawn_by, rejection_withdrawn_by_name,
    rejection_withdrawal_reason, price_conversion ON sales.sales_order_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_item_change();
