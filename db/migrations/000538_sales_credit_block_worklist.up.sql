-- A worklist of the sales orders blocked for credit, and rejecting a
-- blocked order (T77e, T77f; ADR-0066 and ADR-0067, As built T77e and
-- T77f; 03-data-model §3.29).
--
-- An order blocked for credit keeps a record of its block: when it was
-- blocked (credit_blocked_at) and its gross value then, in its own
-- currency (credit_block_gross) and in its company's
-- (credit_block_gross_local), as the confirmation or the change that
-- blocked it valued it for the check. The record describes the order's
-- block while it lasts and the block that was rejected; a release ends
-- the block and clears it, so an order blocked again after a release
-- records the new block.
--
-- A credit manager rejects a blocked order: the order is cancelled, as
-- `:cancel` cancels one (with its reason, who and when), and its block
-- ends `rejected` instead of staying `blocked`. Only a confirmed blocked
-- order is rejected.
--
-- Expand only (06 §6.4): nullable columns the previous version neither
-- reads nor writes, a credit block value more, a branch more in the
-- order's change rule and checks the previous version's rows all pass
-- once backfilled, added NOT VALID and validated by 000539. A server of
-- the previous version blocks an order without writing the record during
-- the rolling upgrade: the record's trigger dates the block then (the
-- statement's transaction time) and leaves its amounts out, which the
-- worklist answers as absent.
ALTER TABLE sales.sales_order
  ADD COLUMN credit_blocked_at timestamptz,
  ADD COLUMN credit_block_gross bigint,
  ADD COLUMN credit_block_gross_local bigint,
  DROP CONSTRAINT sales_order_credit_block_check,
  ADD CONSTRAINT sales_order_credit_block_check CHECK (credit_block IN ('none', 'blocked', 'released', 'rejected')) NOT VALID,
  -- Only a cancelled order's block is rejected.
  ADD CONSTRAINT sales_order_credit_rejected CHECK (credit_block <> 'rejected' OR status = 'cancelled') NOT VALID,
  -- A blocked or rejected order has the date of its block, and no other
  -- order has one; its two amounts are given together, never negative.
  ADD CONSTRAINT sales_order_credit_block_record CHECK ((credit_block IN ('blocked', 'rejected')) = (credit_blocked_at IS NOT NULL)
    AND (credit_block_gross IS NULL) = (credit_block_gross_local IS NULL)
    AND (credit_block_gross IS NULL OR credit_blocked_at IS NOT NULL)
    AND credit_block_gross >= 0 AND credit_block_gross_local >= 0) NOT VALID;

-- The orders blocked before this migration are dated by the audit record
-- of the confirmation or change that blocked them: the latest one of the
-- order that checked its credit (a change of an order blocked already is
-- not checked) and left it blocked. An order the trail does not date (one
-- written without the application) takes its last update's time. Their
-- amounts stay absent: the trail does not keep the gross value in the
-- order's currency. The order's own triggers are set aside for the
-- backfill, which changes neither its status nor its block.
ALTER TABLE sales.sales_order DISABLE TRIGGER sales_order_confirmed_once;
ALTER TABLE sales.sales_order DISABLE TRIGGER sales_order_touch;
-- Tenant rows: under a role that does not bypass row-level security this
-- fails rather than backfill nothing, as 000430.
SET LOCAL row_security = off;
UPDATE sales.sales_order o SET credit_blocked_at = coalesce((SELECT max(a.occurred_at) FROM audit.audit_event a
    WHERE a.tenant_id = o.tenant_id AND a.object_type = 'sales.sales_order' AND a.object_id = o.id
      AND a.action IN ('sales.sales_order.confirm', 'sales.sales_order.change')
      AND a.detail->>'credit_block' = 'blocked' AND a.detail->'credit_check' IS NOT NULL), o.updated_at)
WHERE o.credit_block = 'blocked';
ALTER TABLE sales.sales_order ENABLE TRIGGER sales_order_touch;
ALTER TABLE sales.sales_order ENABLE TRIGGER sales_order_confirmed_once;

-- The record of a block is written with it and changes with it alone:
-- an order entering `blocked` takes the time the application gives, or
-- the transaction's time when it gives none (a server of the previous
-- version); a release clears the record; nothing else changes it.
CREATE FUNCTION sales.keep_sales_order_credit_block() RETURNS trigger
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
ALTER FUNCTION sales.keep_sales_order_credit_block() OWNER TO erp_owner;
CREATE TRIGGER sales_order_credit_block_kept BEFORE UPDATE ON sales.sales_order
  FOR EACH ROW EXECUTE FUNCTION sales.keep_sales_order_credit_block();
GRANT UPDATE (credit_blocked_at, credit_block_gross, credit_block_gross_local) ON sales.sales_order TO erp_app;

-- The application's own changes of an order, as 000355 made them, with
-- one more: a confirmed order blocked for credit is cancelled with its
-- block `rejected` (T77f). Every other cancellation keeps the block the
-- order had.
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

-- The worklist: a company's confirmed orders blocked for credit, the
-- longest blocked first.
CREATE INDEX sales_order_credit_blocked ON sales.sales_order (tenant_id, legal_entity_id, credit_blocked_at, id)
  WHERE status = 'confirmed' AND credit_block = 'blocked';
