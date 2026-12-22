-- Reverts 000600: the order's change rule as 000599 made it, under which
-- a block is lifted only by a change. Nothing is refused: an order whose
-- block a payment lifted reads as one never blocked, a row 000599's rules
-- hold, so no data is lost.

-- The application's own changes of an order, as 000538 made them, with
-- two more: a confirmed order not blocked is blocked without a change (the
-- check at a delivery), and a change of a blocked order lifts its block.
CREATE OR REPLACE FUNCTION sales.check_sales_order_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'confirmed' AND NEW.status = 'confirmed' AND NEW.credit_block = OLD.credit_block AND NEW.changes = OLD.changes
      AND pg_trigger_depth() > 1 THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'confirmed' AND NEW.status = 'confirmed' AND OLD.credit_block = 'blocked' AND NEW.credit_block = 'released'
      AND NEW.changes = OLD.changes THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'confirmed' AND NEW.status = 'confirmed' AND OLD.credit_block = 'none' AND NEW.credit_block = 'blocked'
      AND NEW.changes = OLD.changes THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'draft' AND NEW.status = 'confirmed' AND NEW.credit_block <> 'released' AND NEW.changes = OLD.changes THEN
    RETURN NEW;
  END IF;
  IF OLD.status IN ('draft', 'confirmed') AND NEW.status = OLD.status AND NEW.changes = OLD.changes + 1
      AND (NEW.credit_block = OLD.credit_block OR (OLD.status = 'confirmed' AND NEW.credit_block = 'blocked')
        OR (OLD.status = 'confirmed' AND OLD.credit_block = 'blocked' AND NEW.credit_block = 'none'))
      AND EXISTS (SELECT FROM sales.sales_order_change c
        WHERE c.tenant_id = NEW.tenant_id AND c.sales_order_id = NEW.id AND c.change_no = NEW.changes) THEN
    RETURN NEW;
  END IF;
  IF OLD.status IN ('draft', 'confirmed') AND NEW.status = 'cancelled' AND NEW.changes = OLD.changes
      AND (NEW.credit_block = OLD.credit_block OR (OLD.status = 'confirmed' AND OLD.credit_block = 'blocked' AND NEW.credit_block = 'rejected')) THEN
    IF EXISTS (SELECT FROM sales.sales_order_item i
        WHERE i.tenant_id = NEW.tenant_id AND i.sales_order_id = NEW.id AND i.delivered_quantity > 0) THEN
      RAISE EXCEPTION 'sales order %: something of it is delivered, so it is not cancelled', OLD.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_cancelled_undelivered';
    END IF;
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'sales order %: only a draft changes by being confirmed, once; a block is released once; an order not cancelled is changed by a kept change or cancelled', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_confirmed_once';
END $$;
