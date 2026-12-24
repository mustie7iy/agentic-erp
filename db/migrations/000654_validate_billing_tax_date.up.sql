-- 000653's rules, validated apart so their scans take no lock that blocks
-- writes (06 §6.4).
ALTER TABLE sales.billing_document VALIDATE CONSTRAINT billing_document_tax_date;
ALTER TABLE sales.billing_document VALIDATE CONSTRAINT billing_document_tax_date_warnings;
ALTER TABLE receivables.customer_invoice VALIDATE CONSTRAINT customer_invoice_tax_date;
