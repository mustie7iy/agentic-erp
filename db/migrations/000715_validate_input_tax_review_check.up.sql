-- Validates the check 000714 added NOT VALID, under a lock that lets
-- invoices be read and written meanwhile.
ALTER TABLE payables.supplier_invoice VALIDATE CONSTRAINT supplier_invoice_input_tax_review_check;
