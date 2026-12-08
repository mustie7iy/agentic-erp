-- The day a supplier invoice's price difference was posted on a stock
-- (V549; ADR-0044 As built, stock as at a day; 03-data-model §3.35): the
-- posting date of the invoice's journal entry, which posted it, so the
-- stock's value as at a day counts it from that day, as the stock account
-- does (GET /v1/material-revaluations).
--
-- Expand and migrate (06 §6.4): a column the previous version neither
-- reads nor writes, and a check that every row has it added NOT VALID and
-- validated by 000579. The rows written before are dated by their journal
-- entries (row_security off, so every tenant's rows; under a role that
-- does not bypass row-level security this fails rather than date none),
-- the insert-only trigger set aside for it. A server of the previous
-- version writes rows without the date during the rolling upgrade: the
-- trigger invoice_difference_dated dates them by their entry alike, the
-- one path for both releases; this version writes the date itself.
SET LOCAL row_security = off;

ALTER TABLE inventory.invoice_difference
  ADD COLUMN posting_date date,
  ADD CONSTRAINT invoice_difference_posting_date CHECK (posting_date IS NOT NULL) NOT VALID;

ALTER TABLE inventory.invoice_difference DISABLE TRIGGER invoice_difference_insert_only;
UPDATE inventory.invoice_difference d SET posting_date = e.posting_date
FROM ledger.journal_entry e
WHERE e.tenant_id = d.tenant_id AND e.fiscal_year = d.journal_entry_year AND e.id = d.journal_entry_id;
ALTER TABLE inventory.invoice_difference ENABLE TRIGGER invoice_difference_insert_only;

-- A difference written without its date takes its journal entry's
-- posting date, the entry the same transaction posted.
CREATE FUNCTION inventory.date_invoice_difference() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.posting_date IS NULL THEN
    SELECT e.posting_date INTO NEW.posting_date FROM ledger.journal_entry e
    WHERE e.tenant_id = NEW.tenant_id AND e.fiscal_year = NEW.journal_entry_year AND e.id = NEW.journal_entry_id;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER invoice_difference_dated BEFORE INSERT ON inventory.invoice_difference
  FOR EACH ROW EXECUTE FUNCTION inventory.date_invoice_difference();

-- The list of the valuations' revaluations reads the price changes and
-- the invoice differences in the order they were made.
CREATE INDEX invoice_difference_by_created_at ON inventory.invoice_difference (tenant_id, created_at, id);
CREATE INDEX price_change_by_created_at ON inventory.price_change (tenant_id, created_at, id);
