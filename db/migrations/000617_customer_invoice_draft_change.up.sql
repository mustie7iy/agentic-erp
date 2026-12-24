-- A draft customer invoice, credit memo or debit memo changed or cancelled
-- (V002; ADR-0063 As built V002; 03-data-model §3.26), as payables changes
-- and cancels a parked supplier invoice. A draft a person entered changes
-- what it was entered with, its items too, keeping its number, company,
-- customer, kind and source; or it is cancelled once, with the reason
-- given, and keeps its number, so the range shows why the number posted
-- nothing. Nothing changes a cancelled document.
--
-- Expand only (06 §6.4): a nullable column, a status more, a check on
-- them, the update grant changing and cancelling need, the item grant and
-- the triggers admitting them; the previous version neither reads nor
-- writes the new columns, never writes the new status and never changes a
-- draft or its items. is_removed is read from this release and written
-- from the next (two releases, coordinator 2026-12-20): no item is
-- flagged while a version that does not filter on it may still run. The changed and new checks are added NOT VALID,
-- reading no row under the lock (every row satisfies them: none is
-- cancelled), and 000618 validates them.
ALTER TABLE receivables.customer_invoice
  ADD COLUMN cancellation_reason text,
  DROP CONSTRAINT customer_invoice_status_check,
  ADD CONSTRAINT customer_invoice_status_check CHECK (status IN ('draft', 'posted', 'reversed', 'cancelled')) NOT VALID,
  -- A cancelled document names a reason of 1 to 200 characters that is
  -- not white space alone; no other has one.
  ADD CONSTRAINT customer_invoice_cancelled CHECK (
    (status = 'cancelled') = (cancellation_reason IS NOT NULL)
    AND (cancellation_reason IS NULL OR (length(cancellation_reason) BETWEEN 1 AND 200 AND btrim(cancellation_reason) <> ''))) NOT VALID;

-- A draft changes what it was entered with, keeping its number, company,
-- customer, kind and source, or moves to posted or cancelled, once; a
-- draft another context entered only posts, which that context does in
-- the transaction it enters it in; a
-- posted document moves to reversed, once, keeping what it posted with;
-- nothing changes a reversed or cancelled one.
CREATE OR REPLACE FUNCTION receivables.check_customer_invoice_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'draft' AND NEW.status IN ('draft', 'posted', 'cancelled')
      AND (NEW.document_number, NEW.legal_entity_id, NEW.customer_id, NEW.kind, NEW.source_document_id, NEW.source_document_number)
        IS NOT DISTINCT FROM (OLD.document_number, OLD.legal_entity_id, OLD.customer_id, OLD.kind, OLD.source_document_id, OLD.source_document_number)
      AND (NEW.status = 'posted' OR OLD.source_document_id IS NULL) THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'posted' AND NEW.status = 'reversed'
      AND (NEW.posting_date, NEW.payment_term_code, NEW.net_due_date, NEW.journal_entry_year, NEW.journal_entry_id)
        IS NOT DISTINCT FROM (OLD.posting_date, OLD.payment_term_code, OLD.net_due_date, OLD.journal_entry_year, OLD.journal_entry_id) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'customer invoice %: only a draft is changed, posted or cancelled and a posted document reversed, keeping what it posted with', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_invoice_posted_once';
END $$;
GRANT UPDATE (invoice_date, currency, net_amount, tax_amount, gross_amount, reference_invoice_id, cancellation_reason)
  ON receivables.customer_invoice TO erp_app;

-- A draft's items are changed in place and added to by number, as
-- payables' are (000015); the application deletes nothing (06 §6.3,
-- TestDesignRules). Removing items marks them is_removed, which this
-- release's reads filter on and the next release writes and grants (06
-- §6.4: the previous version, which does not filter on it, may run
-- beside this one). An item is written or changed only while its document is a draft,
-- which an entry is. No item is deleted.
ALTER TABLE receivables.customer_invoice_item ADD COLUMN is_removed boolean NOT NULL DEFAULT false;
DROP TRIGGER customer_invoice_item_immutable ON receivables.customer_invoice_item;
CREATE FUNCTION receivables.check_customer_invoice_item_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  -- The erasure of the item's tenant deletes it, as platform.forbid_mutation,
  -- the trigger this one replaces, let it (platform.erase_tenant sets
  -- app.erasing to the tenant; batch 141's TestBatch141Erasure).
  -- Nested, as plpgsql does not promise to read OLD only for a DELETE in
  -- one condition.
  IF TG_OP = 'DELETE' THEN
    IF coalesce(current_setting('app.erasing', true), '') = OLD.tenant_id::text THEN
      RETURN OLD;
    END IF;
  END IF;
  -- An item of no document is the foreign key's to refuse.
  IF TG_OP <> 'DELETE' AND NOT EXISTS (SELECT FROM receivables.customer_invoice
      WHERE tenant_id = NEW.tenant_id AND id = NEW.customer_invoice_id AND status <> 'draft') THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'customer invoice %: only a draft''s items are written, changed or removed, and no item is deleted',
      CASE WHEN TG_OP = 'DELETE' THEN OLD.customer_invoice_id ELSE NEW.customer_invoice_id END
    USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_invoice_item_of_draft';
END $$;
ALTER FUNCTION receivables.check_customer_invoice_item_change() OWNER TO erp_owner;
CREATE TRIGGER customer_invoice_item_of_draft BEFORE INSERT OR UPDATE OR DELETE ON receivables.customer_invoice_item
  FOR EACH ROW EXECUTE FUNCTION receivables.check_customer_invoice_item_change();
GRANT UPDATE (description, account_id, net_amount, tax_code, tax_amount, cost_center_id, profit_center_id, tax_jurisdiction, goods_type, gtin)
  ON receivables.customer_invoice_item TO erp_app;
