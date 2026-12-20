-- The characteristics are what posted segments were derived from, which
-- the previous version cannot hold: the revert is refused while a row has
-- one rather than dropping it (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_item WHERE item_key IS NOT NULL)
    OR EXISTS (SELECT FROM inventory.movement WHERE customer_id IS NOT NULL OR item_key IS NOT NULL) THEN
    RAISE EXCEPTION 'delivery items or movements with profitability characteristics exist: 000593 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE inventory.movement DROP COLUMN item_key, DROP COLUMN customer_id;
ALTER TABLE shipping.outbound_delivery_item DROP COLUMN item_key;
