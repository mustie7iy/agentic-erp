-- A requested delivery date per sales order item (V253; ADR-0067, As
-- built V253; 03-data-model §3.29), as SAP's VA01/VA02 keep a requested
-- delivery date on each item's schedule line (VBEP-EDATU, from memory, for
-- the specialist). An item asks for its own day, the order's date or
-- later; an item without one takes the order's requested delivery date,
-- as before V253. Its availability check, its schedule lines, what its
-- outbound deliveries take of a later line and the planning run's demand
-- are on the item's day. A person sets the day when the order is created,
-- when a change adds the item, and changes or clears it by a change, which
-- keeps the day before and after in the change's items.
--
-- Expand only (06 §6.4): a nullable column the previous version neither
-- reads nor writes (each item it writes takes its order's date, as it
-- did), a trigger that holds the column to the order's date and to a kept
-- change, and the grant a change needs.
ALTER TABLE sales.sales_order_item ADD COLUMN requested_delivery_date date;

-- An item's requested delivery date is its order's date or later, as the
-- order's own is (sales_order_requested_delivery, 000355), and changes
-- only with the order's next change kept (the order's change rule,
-- 000355, requires that change's record before the order's count moves),
-- while the order is not cancelled. Runs as the invoker: the order it
-- reads is the item's own tenant's, which row-level security shows.
CREATE FUNCTION sales.check_sales_order_item_requested_delivery() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.requested_delivery_date IS NOT DISTINCT FROM OLD.requested_delivery_date THEN
    RETURN NEW;
  END IF;
  IF NEW.requested_delivery_date IS NOT NULL AND NOT EXISTS (SELECT FROM sales.sales_order o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND o.order_date <= NEW.requested_delivery_date) THEN
    RAISE EXCEPTION 'sales order % item %: delivery is asked for on the order''s date or later', NEW.sales_order_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_requested_delivery';
  END IF;
  IF TG_OP = 'UPDATE' AND NOT EXISTS (SELECT FROM sales.sales_order o JOIN sales.sales_order_change c
        ON c.tenant_id = o.tenant_id AND c.sales_order_id = o.id AND c.change_no = o.changes + 1
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id AND o.status IN ('draft', 'confirmed')) THEN
    RAISE EXCEPTION 'sales order % item %: its requested delivery date changes by a kept change of an order not cancelled',
      NEW.sales_order_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_item_requested_delivery_changed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION sales.check_sales_order_item_requested_delivery() OWNER TO erp_owner;
CREATE TRIGGER sales_order_item_requested_delivery BEFORE INSERT OR UPDATE OF requested_delivery_date ON sales.sales_order_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_item_requested_delivery();
GRANT UPDATE (requested_delivery_date) ON sales.sales_order_item TO erp_app;
