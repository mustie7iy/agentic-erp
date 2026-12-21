-- An item's key is what its revenue line's segment was derived from, which
-- the previous version cannot hold: the revert is refused while an item
-- has one rather than dropping it (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_invoice_item WHERE item_key IS NOT NULL) THEN
    RAISE EXCEPTION 'customer invoice items with an item key exist: 000601 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE receivables.customer_invoice_item DROP COLUMN item_key;
