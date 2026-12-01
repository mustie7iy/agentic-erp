-- Reverts 000538. A rejected block, which the previous version knows none
-- of, and a block's recorded value, which nothing else holds, are refused
-- rather than dropped (06 §6.4: a down migration loses no data). A block's
-- date alone is no such loss: the up dates the blocks it finds from the
-- audit trail, as it would again.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order WHERE credit_block = 'rejected' OR credit_block_gross IS NOT NULL) THEN
    RAISE EXCEPTION 'rejected credit blocks or recorded block values exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP INDEX sales.sales_order_credit_blocked;
-- The change rule as 000355 made it.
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
  IF OLD.status IN ('draft', 'confirmed') AND NEW.status = 'cancelled' AND NEW.credit_block = OLD.credit_block AND NEW.changes = OLD.changes THEN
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
REVOKE UPDATE (credit_blocked_at, credit_block_gross, credit_block_gross_local) ON sales.sales_order FROM erp_app;
DROP TRIGGER sales_order_credit_block_kept ON sales.sales_order;
DROP FUNCTION sales.keep_sales_order_credit_block();
ALTER TABLE sales.sales_order
  DROP CONSTRAINT sales_order_credit_block_record,
  DROP CONSTRAINT sales_order_credit_rejected,
  DROP CONSTRAINT sales_order_credit_block_check,
  ADD CONSTRAINT sales_order_credit_block_check CHECK (credit_block IN ('none', 'blocked', 'released')),
  DROP COLUMN credit_block_gross_local,
  DROP COLUMN credit_block_gross,
  DROP COLUMN credit_blocked_at;
