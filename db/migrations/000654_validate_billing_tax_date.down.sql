-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000653's state by adding them back NOT VALID.
ALTER TABLE sales.billing_document
  DROP CONSTRAINT billing_document_tax_date,
  ADD CONSTRAINT billing_document_tax_date CHECK (tax_date <= billing_date) NOT VALID,
  DROP CONSTRAINT billing_document_tax_date_warnings,
  ADD CONSTRAINT billing_document_tax_date_warnings CHECK (jsonb_typeof(tax_date_warnings) = 'array') NOT VALID;
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_tax_date,
  ADD CONSTRAINT customer_invoice_tax_date CHECK (tax_date IS NULL OR tax_date <= invoice_date AND source_document_id IS NOT NULL) NOT VALID;
