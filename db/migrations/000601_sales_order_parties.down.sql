-- Orders' parties other than their customer, which the previous version
-- cannot hold, are refused rather than dropped (06 §6.4: a down migration
-- loses no data); parties that are each the customer are what the
-- previous version reads. With none other, the down drops what 000601
-- added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order WHERE ship_to_id <> customer_id OR bill_to_id <> customer_id OR payer_id <> customer_id) THEN
    RAISE EXCEPTION 'sales orders name ship-to, bill-to or payer parties other than their customer; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE sales.sales_order DROP CONSTRAINT sales_order_parties_check, DROP COLUMN ship_to_id, DROP COLUMN bill_to_id, DROP COLUMN payer_id;
