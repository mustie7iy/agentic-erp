-- Who reviewed, and when, that an invoice's input tax may be claimed
-- although its supplier's tax number is a non-resident simplified
-- registration's (ADR-0088; product owner 2026-12-30: "Do not claim input
-- tax on them without review"). Written when a person releases the invoice
-- from hold and cleared when its tax or currency changes; an invoice that
-- needs the review does not post without it.
--
-- Expand only (06 §6.4): nullable columns the previous version does not
-- name; an invoice it posts meanwhile is posted without the review, as
-- all were.
ALTER TABLE payables.supplier_invoice
  ADD COLUMN input_tax_reviewed_at timestamptz,
  ADD COLUMN input_tax_reviewed_by uuid,
  ADD CONSTRAINT supplier_invoice_input_tax_review_check CHECK ((input_tax_reviewed_at IS NULL) = (input_tax_reviewed_by IS NULL)) NOT VALID;
