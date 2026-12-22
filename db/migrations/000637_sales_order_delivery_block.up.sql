-- A delivery block on a sales order (V259; ADR-0067, As built V259;
-- 03-data-model §3.29), as SAP's VA01/VA02 set an order's delivery block
-- (VBAK-LIFSK, the blocks configured in TVLS; from memory, for the
-- specialist). A person sets a block when the order is created or by a
-- change, naming one of the configuration's delivery blocks
-- (sales.delivery_blocks), whose description the order keeps as it was
-- then, and removes it by a change. While it stands the order takes no
-- delivery: a confirmation (T78c) and a goods issue's delivery (S2b1) are
-- refused here as a credit block refuses them (000300), and the
-- application refuses an outbound delivery's assignment before it. The
-- change that set or removed it keeps the block before and after.
--
-- Expand only (06 §6.4): nullable columns, a column with a default and
-- checks over them alone, the grant a change needs, a trigger that holds
-- the block to a kept change, and the delivery's trigger replaced by one
-- that answers the previous version's deliveries as before (it writes no
-- block, so every order it delivers is unblocked).
ALTER TABLE sales.sales_order
  ADD COLUMN delivery_block_code text,
  ADD COLUMN delivery_block text,
  -- Both or neither: a code and a description as the configuration's (1 to 10 capitals, digits or underscores; 1 to
  -- 80 characters).
  ADD CONSTRAINT sales_order_delivery_block CHECK ((delivery_block_code IS NULL) = (delivery_block IS NULL)
    AND delivery_block_code ~ '^[A-Z0-9_]{1,10}$' AND char_length(delivery_block) BETWEEN 1 AND 80);

ALTER TABLE sales.sales_order_change
  -- Whether the change set, removed or replaced the order's delivery block, and the block before and after it: a
  -- code with its description, or neither for none. A change that kept the block names none.
  ADD COLUMN delivery_block_changed boolean NOT NULL DEFAULT false,
  ADD COLUMN delivery_block_code_before text,
  ADD COLUMN delivery_block_before text,
  ADD COLUMN delivery_block_code_after text,
  ADD COLUMN delivery_block_after text,
  ADD CONSTRAINT sales_order_change_delivery_block CHECK ((delivery_block_code_before IS NULL) = (delivery_block_before IS NULL)
    AND (delivery_block_code_after IS NULL) = (delivery_block_after IS NULL)
    AND (delivery_block_changed OR (delivery_block_code_before IS NULL AND delivery_block_code_after IS NULL))
    AND (NOT delivery_block_changed OR delivery_block_code_before IS DISTINCT FROM delivery_block_code_after)
    AND delivery_block_code_before ~ '^[A-Z0-9_]{1,10}$' AND delivery_block_code_after ~ '^[A-Z0-9_]{1,10}$'
    AND char_length(delivery_block_before) BETWEEN 1 AND 80 AND char_length(delivery_block_after) BETWEEN 1 AND 80);

-- An order's delivery block changes only with the order's next change
-- kept (the order's change rule, 000538, requires that change's record),
-- never with its confirmation, a credit release or its cancellation, and
-- not from a trigger: what blocked or released an order is always a
-- change a person made. Runs as the invoker: it reads nothing.
CREATE FUNCTION sales.check_sales_order_delivery_block() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF (NEW.delivery_block_code, NEW.delivery_block) IS DISTINCT FROM (OLD.delivery_block_code, OLD.delivery_block)
      AND NEW.changes <> OLD.changes + 1 THEN
    RAISE EXCEPTION 'sales order %: its delivery block is set or removed by a kept change', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_delivery_block_changed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION sales.check_sales_order_delivery_block() OWNER TO erp_owner;
CREATE TRIGGER sales_order_delivery_block_changed BEFORE UPDATE ON sales.sales_order
  FOR EACH ROW EXECUTE FUNCTION sales.check_sales_order_delivery_block();
GRANT UPDATE (delivery_block_code, delivery_block) ON sales.sales_order TO erp_app;

-- An order blocked for credit (000300) or for delivery takes no delivery,
-- confirmed by hand or by a goods issue: the delivery's trigger (000292)
-- finds a confirmed order with neither block.
CREATE OR REPLACE FUNCTION sales.record_delivery() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
  UPDATE sales.sales_order SET version = version + 1, updated_by = NEW.created_by
  WHERE tenant_id = NEW.tenant_id AND id = NEW.sales_order_id AND status = 'confirmed' AND credit_block <> 'blocked'
    AND delivery_block_code IS NULL;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'delivery %: its sales order is not confirmed, or is blocked for credit or for delivery', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'delivery_order_confirmed';
  END IF;
  RETURN NULL;
END $$;

-- The orders blocked for delivery, a company's at a time (the list's
-- delivery_blocked filter).
CREATE INDEX sales_order_delivery_blocked ON sales.sales_order (tenant_id, legal_entity_id, order_date, id)
  WHERE delivery_block_code IS NOT NULL;
