-- Reverts 000578. The date is derived from the journal entries, which
-- keep it, so dropping it loses no data (06 §6.4).
DROP INDEX inventory.price_change_by_created_at;
DROP INDEX inventory.invoice_difference_by_created_at;
DROP TRIGGER invoice_difference_dated ON inventory.invoice_difference;
DROP FUNCTION inventory.date_invoice_difference();
ALTER TABLE inventory.invoice_difference
  DROP CONSTRAINT invoice_difference_posting_date,
  DROP COLUMN posting_date;
