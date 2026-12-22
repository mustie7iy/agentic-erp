-- A sales order's credit checked again at its delivery and when it
-- changes (V063; ADR-0066 and ADR-0067, As built V063; 03-data-model
-- §3.29).
--
-- Two moves of an order's credit block join the order's change rule and
-- the record of its block:
--   - an order not blocked is blocked, its change count kept, when the
--     credit check at an outbound delivery's creation finds its customer
--     over the limit: the block takes its record as a confirmation's does;
--   - a blocked order changed by a kept change is checked again: within
--     the limit its block is lifted (`none`) and its record cleared, as a
--     release clears it; still over it, the order stays blocked and its
--     record takes the value the change checked, its date kept, so the
--     worklist ages the block from when it began.
--
-- Expand only (06 §6.4): the previous version neither makes these moves
-- nor reads anything they write differently.

CREATE OR REPLACE FUNCTION sales.keep_sales_order_credit_block() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.credit_block = 'blocked' AND OLD.credit_block <> 'blocked' THEN
    NEW.credit_blocked_at := coalesce(NEW.credit_blocked_at, now());
    RETURN NEW;
  END IF;
  IF NEW.credit_block IN ('released', 'none') AND OLD.credit_block = 'blocked' THEN
    NEW.credit_blocked_at := NULL;
    NEW.credit_block_gross := NULL;
    NEW.credit_block_gross_local := NULL;
    RETURN NEW;
  END IF;
  IF NEW.credit_block = 'blocked' AND OLD.credit_block = 'blocked' AND NEW.changes = OLD.changes + 1
      AND NEW.credit_blocked_at = OLD.credit_blocked_at THEN
    RETURN NEW; -- a change checked the blocked order again: its value, not its date
  END IF;
  IF (NEW.credit_blocked_at, NEW.credit_block_gross, NEW.credit_block_gross_local)
      IS DISTINCT FROM (OLD.credit_blocked_at, OLD.credit_block_gross, OLD.credit_block_gross_local) THEN
    RAISE EXCEPTION 'sales order %: the record of its credit block is written when it is blocked and cleared when it is released', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_credit_block_kept';
  END IF;
  RETURN NEW;
END $$;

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
