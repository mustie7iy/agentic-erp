-- Billing documents addressed or posted to a party other than their
-- customer, and customer invoices naming a sold-to party, which the
-- previous version cannot hold (it bills and posts to the customer), are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
-- Parties that are each the customer are what the previous version
-- reads. The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.billing_document WHERE bill_to_id <> customer_id OR payer_id <> customer_id)
      OR EXISTS (SELECT FROM receivables.customer_invoice WHERE sold_to_id IS NOT NULL) THEN
    RAISE EXCEPTION 'billing documents name a bill-to party or payer other than their customer, or customer invoices a sold-to party; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP INDEX sales.sales_order_by_payer;
DROP TRIGGER billing_document_parties_of_order ON sales.billing_document;
DROP FUNCTION sales.check_billing_document_parties();
ALTER TABLE receivables.customer_invoice DROP CONSTRAINT customer_invoice_sold_to, DROP COLUMN sold_to_id;
ALTER TABLE sales.billing_document DROP CONSTRAINT billing_document_parties, DROP COLUMN payer_id, DROP COLUMN bill_to_id;
