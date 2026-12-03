-- Validates the check 000552 added NOT VALID (06 §6.4), scanning the
-- table without blocking writes: every invoice difference has its
-- posting date.
ALTER TABLE inventory.invoice_difference VALIDATE CONSTRAINT invoice_difference_posting_date;
