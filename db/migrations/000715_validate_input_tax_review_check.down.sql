-- A validated constraint cannot be marked unvalidated again: the down
-- restores 000714's state by adding the check back NOT VALID.
ALTER TABLE payables.supplier_invoice DROP CONSTRAINT supplier_invoice_input_tax_review_check,
  ADD CONSTRAINT supplier_invoice_input_tax_review_check CHECK ((input_tax_reviewed_at IS NULL) = (input_tax_reviewed_by IS NULL)) NOT VALID;
