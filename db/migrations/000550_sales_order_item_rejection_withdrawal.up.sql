-- The rejection of an order item's rest withdrawn (T78g; ADR-0067, As
-- built T78g; 03-data-model §3.29), as SAP's VA02 clears an item's reason
-- for rejection (from memory). A withdrawal is a change of an order that
-- is not cancelled: the item takes back the quantity and the net value
-- the change that rejected its rest kept as its values before (an entry
-- `rejected` of sales.sales_order_change's items, written once), while it
-- holds what that change left it, and the rejection stays on the item,
-- marked with the change that withdrew it, who withdrew it, by id and by
-- name as it was then, when and why. The item is then an item like any
-- other: its quantity and price change by the rules of a change, and its
-- rejection and withdrawal stay as they were made.
--
-- Expand only (06 §6.4): nullable columns and a check over them, the
-- grant a withdrawal needs, and the item rule replaced by one that
-- answers the previous version's updates as before (it neither reads nor
-- writes the columns, so every item it changes has no withdrawal).
ALTER TABLE sales.sales_order_item
  -- The change that withdrew the rejection: sales_order_item_change requires the order's next kept change, so a number above the rejection's.
  ADD COLUMN rejection_withdrawn_in_change integer,
  ADD COLUMN rejection_withdrawn_at timestamptz,
  ADD COLUMN rejection_withdrawn_by uuid, -- identity context
  -- The principal's display name as identity holds it then, as a cancellation keeps its canceller's (000355).
  ADD COLUMN rejection_withdrawn_by_name text,
  ADD COLUMN rejection_withdrawal_reason text,
  -- All five or none, only on an item whose rest is rejected, in a later change; a reason as a change's (not white space,
  -- at most 500 characters).
  ADD CONSTRAINT sales_order_item_rejection_withdrawal CHECK ((rejection_withdrawn_in_change IS NULL) = (rejection_withdrawn_at IS NULL)
    AND (rejection_withdrawn_in_change IS NULL) = (rejection_withdrawn_by IS NULL)
    AND (rejection_withdrawn_in_change IS NULL) = (rejection_withdrawn_by_name IS NULL)
    AND (rejection_withdrawn_in_change IS NULL) = (rejection_withdrawal_reason IS NULL)
    AND (rejection_withdrawn_in_change IS NULL OR rejected_in_change IS NOT NULL AND rejection_withdrawn_in_change > rejected_in_change)
    AND btrim(rejection_withdrawal_reason) <> '' AND char_length(rejection_withdrawal_reason) <= 500);

-- An order item's quantity and price change only while the order is not
-- cancelled and nothing of the item is billed (000355); it is removed
-- (000368), its rest rejected (000541) or that rejection withdrawn only
-- in the transaction that keeps the order's next change, naming that
-- change; a removed item, and one whose rest is rejected while the
-- rejection stands, changes no more. A rejection and its withdrawal are
-- kept as they were made. A withdrawal changes an item of which something
-- is billed too, as a rejection does, since what is billed is valued at
-- the same share of the same net value before and after: it sets the
-- quantity and the net value to those the rejection's change kept as
-- before, of an item that holds the quantity, the net value and the
-- price that change left it, and nothing else of its pricing.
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
DROP TRIGGER sales_order_item_change ON sales.sales_order_item;
CREATE TRIGGER sales_order_item_change
  BEFORE UPDATE OF quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_change, rejected_in_change, rejected_quantity,
    rejection_reason_code, rejection_reason, rejection_withdrawn_in_change, rejection_withdrawn_at, rejection_withdrawn_by, rejection_withdrawn_by_name,
    rejection_withdrawal_reason ON sales.sales_order_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_item_change();
GRANT UPDATE (rejection_withdrawn_in_change, rejection_withdrawn_at, rejection_withdrawn_by, rejection_withdrawn_by_name, rejection_withdrawal_reason)
  ON sales.sales_order_item TO erp_app;
