-- What an item of a quotation or a sales order is billed by (V287;
-- ADR-0067, As built V287): `delivery`, what is delivered of it, as
-- every item was billed so far, or `order`, what is ordered, with no
-- delivery: a service or a charge. An order item billed as ordered may
-- have more billed than is delivered, never more than is ordered; every
-- other item keeps 000291's rule. Expand only (06 §6.4): new columns
-- whose default is every existing row's, their rules and the widened
-- quantities rule added NOT VALID and validated by 000643. The billing
-- basis is fixed once written: the application is granted no update of
-- it.
ALTER TABLE sales.quotation_item
  ADD COLUMN billing_basis text NOT NULL DEFAULT 'delivery',
  ADD CONSTRAINT quotation_item_billing_basis CHECK (billing_basis IN ('delivery', 'order')) NOT VALID;
ALTER TABLE sales.sales_order_item
  ADD COLUMN billing_basis text NOT NULL DEFAULT 'delivery',
  ADD CONSTRAINT sales_order_item_billing_basis CHECK (billing_basis IN ('delivery', 'order')) NOT VALID,
  DROP CONSTRAINT sales_order_item_quantities,
  ADD CONSTRAINT sales_order_item_quantities CHECK (billed_quantity >= 0 AND delivered_quantity <= quantity
    AND (billed_quantity <= delivered_quantity OR (billing_basis = 'order' AND billed_quantity <= quantity))) NOT VALID;

-- An order is cancelled while nothing of it is delivered (000355,
-- sales_order_cancelled_undelivered), and so while nothing of it is
-- billed, which an item billed as ordered can be without a delivery. A
-- trigger of its own, beside the order's change rule, which it leaves as
-- it is.
CREATE FUNCTION sales.check_sales_order_cancelled_unbilled() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order_item i
      WHERE i.tenant_id = NEW.tenant_id AND i.sales_order_id = NEW.id AND i.billed_quantity > 0) THEN
    RAISE EXCEPTION 'sales order %: something of it is billed, so it is not cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_cancelled_unbilled';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER sales_order_cancelled_unbilled BEFORE UPDATE OF status ON sales.sales_order
  FOR EACH ROW WHEN (NEW.status = 'cancelled' AND OLD.status <> 'cancelled')
  EXECUTE FUNCTION sales.check_sales_order_cancelled_unbilled();
