-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000552's state by adding it back NOT VALID.
ALTER TABLE inventory.invoice_difference
  DROP CONSTRAINT invoice_difference_posting_date,
  ADD CONSTRAINT invoice_difference_posting_date CHECK (posting_date IS NOT NULL) NOT VALID;
