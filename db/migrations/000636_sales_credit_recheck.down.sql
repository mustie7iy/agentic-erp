-- Reverts 000636: the record of a credit block and the order's change
-- rule as 000538 made them. Nothing is refused: the moves 000636 admits
-- leave rows the rules of 000538 hold (a block lifted reads as never
-- blocked, a block made at a delivery as one made at a confirmation, a
-- re-checked block's value as one written with it), so no data is lost.
CREATE OR REPLACE FUNCTION sales.keep_sales_order_credit_block() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.credit_block = 'blocked' AND OLD.credit_block <> 'blocked' THEN
    NEW.credit_blocked_at := coalesce(NEW.credit_blocked_at, now());
    RETURN NEW;
  END IF;
  IF NEW.credit_block = 'released' AND OLD.credit_block = 'blocked' THEN
    NEW.credit_blocked_at := NULL;
    NEW.credit_block_gross := NULL;
    NEW.credit_block_gross_local := NULL;
    RETURN NEW;
  END IF;
  IF (NEW.credit_blocked_at, NEW.credit_block_gross, NEW.credit_block_gross_local)
      IS DISTINCT FROM (OLD.credit_blocked_at, OLD.credit_block_gross, OLD.credit_block_gross_local) THEN
    RAISE EXCEPTION 'sales order %: the record of its credit block is written when it is blocked and cleared when it is released', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_credit_block_kept';
  END IF;
  RETURN NEW;
END $$;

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
  IF OLD.status = 'draft' AND NEW.status = 'confirmed' AND NEW.credit_block <> 'released' AND NEW.changes = OLD.changes THEN
    RETURN NEW;
  END IF;
  IF OLD.status IN ('draft', 'confirmed') AND NEW.status = OLD.status AND NEW.changes = OLD.changes + 1
      AND (NEW.credit_block = OLD.credit_block OR (OLD.status = 'confirmed' AND NEW.credit_block = 'blocked'))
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
