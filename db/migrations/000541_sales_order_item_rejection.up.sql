-- A sales order item's undelivered rest rejected with a reason (T78f;
-- ADR-0067, As built T78f; 03-data-model §3.29), as SAP's VA02 sets an
-- item's reason for rejection (VBAP-ABGRU, from memory). A change of an
-- order that is not cancelled rejects the rest of an item of which
-- something is delivered, nothing is in an outbound delivery and
-- something is still open: the item keeps what is delivered as its
-- quantity and the value of that as its net value, the order item's net
-- value × delivered ÷ ordered rounded half away from zero, which is what
-- its billing documents bill of it in all (T79a), and records the rest it
-- took off, the reason's code (configuration sales.rejection_reasons) with
-- its description as it was then, and the change, after which the item changes no more. Everything that reads
-- an item's quantity and net value (delivery, billing, credit exposure,
-- the liquidity forecast, availability, MRP, revenue) then reads what
-- stays ordered, as after a lower quantity.
--
-- Expand only (06 §6.4): nullable columns and a check over them alone,
-- the grant a rejection needs, and the item rule replaced by one that
-- answers the previous version's updates as before (it neither reads nor
-- writes the columns, so every item it changes is unrejected).
ALTER TABLE sales.sales_order_item
  -- The change that rejected the rest: sales_order_item_change requires the order's next kept change, so a number above 0.
  ADD COLUMN rejected_in_change integer,
  ADD COLUMN rejected_quantity numeric(20,6),
  ADD COLUMN rejection_reason_code text,
  ADD COLUMN rejection_reason text,
  -- All four or none; a rest is more than nothing; a code and a description as the configuration's (1 to 10
  -- capitals, digits or underscores; 1 to 80 characters); a removed item has nothing delivered, so nothing of it
  -- is rejected.
  ADD CONSTRAINT sales_order_item_rejection CHECK ((rejected_in_change IS NULL) = (rejected_quantity IS NULL)
    AND (rejected_in_change IS NULL) = (rejection_reason_code IS NULL) AND (rejected_in_change IS NULL) = (rejection_reason IS NULL)
    AND rejected_quantity > 0 AND rejection_reason_code ~ '^[A-Z0-9_]{1,10}$' AND char_length(rejection_reason) BETWEEN 1 AND 80
    AND (removed_in_change IS NULL OR rejected_in_change IS NULL));

-- An order item's quantity and price change only while the order is not
-- cancelled and nothing of the item is billed (000355); it is removed
-- (000368) or its rest rejected only in the transaction that keeps the
-- order's next change, naming that change, and a removed or rejected
-- item changes no more. A rejection changes the item of which something
-- is billed too, since it keeps its price and what is delivered, so
-- everything billed: it sets the quantity to what is delivered, the net
-- value to the value of that and the rest to what it took off, of an item
-- with something delivered, something open and nothing in an outbound
-- delivery, and nothing else of its pricing.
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
GRANT UPDATE (rejected_in_change, rejected_quantity, rejection_reason_code, rejection_reason) ON sales.sales_order_item TO erp_app;
