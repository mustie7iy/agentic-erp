-- A tax date other than the document's date, which the previous version
-- reads as the document's date and so would tax and report otherwise, is
-- refused rather than dropped (06 §6.4: a down migration loses no data);
-- so is a document whose invoice the rule warned was late. The supply
-- date is dropped with them: it is derived from the order's deliveries,
-- which stay, and the previous version neither stores nor reads it. The
-- guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.billing_document WHERE tax_date <> billing_date OR tax_date_warnings <> '[]')
      OR EXISTS (SELECT FROM receivables.customer_invoice WHERE tax_date <> invoice_date) THEN
    RAISE EXCEPTION 'billing documents or customer invoices have a tax date other than their date; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE receivables.customer_invoice DROP COLUMN tax_date;
ALTER TABLE sales.billing_document DROP COLUMN tax_date_warnings, DROP COLUMN supply_date, DROP COLUMN tax_date;
