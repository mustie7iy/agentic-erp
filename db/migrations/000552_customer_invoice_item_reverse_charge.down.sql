-- Items' goods types and GTINs, which the previous version cannot hold,
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data). With none, the down drops what 000552 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_invoice_item WHERE goods_type IS NOT NULL) THEN
    RAISE EXCEPTION 'customer invoice items under the reverse charge exist; the previous version cannot hold their goods types' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE receivables.customer_invoice_item
  DROP CONSTRAINT customer_invoice_item_gtin,
  DROP CONSTRAINT customer_invoice_item_goods_type,
  DROP CONSTRAINT customer_invoice_item_reverse_charge,
  DROP COLUMN gtin,
  DROP COLUMN goods_type;
