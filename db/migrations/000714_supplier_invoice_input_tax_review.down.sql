-- Reverts 000714; the audit trail keeps the reviews.
ALTER TABLE payables.supplier_invoice DROP COLUMN input_tax_reviewed_at, DROP COLUMN input_tax_reviewed_by;
