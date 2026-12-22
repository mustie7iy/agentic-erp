-- The tax date of a billing document and of the customer invoice it posts
-- as (V294; ADR-0067, As built V294): the date of supply the company's tax
-- date rule gives (config tax_settings.tax_date, from its country pack),
-- which decides the invoice's tax rates and its tax return period, where
-- until now the billing date did. A billing document keeps it with the
-- first goods issue or delivery of what it bills (supply_date, absent
-- when it bills nothing delivered) and the warnings the rule gave when it
-- was created (an invoice issued late after its supply). The customer
-- invoice keeps it only when billing gave it, which only a document
-- entered from a source document does; absent, its tax date is its
-- invoice date, as before. Neither is ever after its document's date.
-- Expand only (06 §6.4): nullable columns, which the previous version
-- neither reads nor writes (a row it writes reads as the billing or
-- invoice date, as it meant), their rules added NOT VALID and validated by
-- 000602. Nothing changes them once written: the application is granted
-- no update of either table's new columns.
ALTER TABLE sales.billing_document
  ADD COLUMN tax_date date,
  ADD COLUMN supply_date date,
  ADD COLUMN tax_date_warnings jsonb NOT NULL DEFAULT '[]',
  ADD CONSTRAINT billing_document_tax_date CHECK (tax_date <= billing_date) NOT VALID,
  ADD CONSTRAINT billing_document_tax_date_warnings CHECK (jsonb_typeof(tax_date_warnings) = 'array') NOT VALID;
ALTER TABLE receivables.customer_invoice
  ADD COLUMN tax_date date,
  ADD CONSTRAINT customer_invoice_tax_date CHECK (tax_date IS NULL OR tax_date <= invoice_date AND source_document_id IS NOT NULL) NOT VALID;
