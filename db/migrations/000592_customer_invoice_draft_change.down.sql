-- The revert is refused while a document was cancelled, the previous
-- version knowing no cancelled status and its number staying used, and
-- while a draft's item was removed, which the previous version would
-- read as one of its items.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_invoice WHERE status = 'cancelled') THEN
    RAISE EXCEPTION 'cancelled customer invoices exist: 000592 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
  IF EXISTS (SELECT FROM receivables.customer_invoice_item WHERE is_removed) THEN
    RAISE EXCEPTION 'removed customer invoice items exist: 000592 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (description, account_id, net_amount, tax_code, tax_amount, cost_center_id, profit_center_id, tax_jurisdiction, goods_type, gtin)
  ON receivables.customer_invoice_item FROM erp_app;
DROP TRIGGER customer_invoice_item_of_draft ON receivables.customer_invoice_item;
DROP FUNCTION receivables.check_customer_invoice_item_change();
CREATE TRIGGER customer_invoice_item_immutable BEFORE UPDATE OR DELETE ON receivables.customer_invoice_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
ALTER TABLE receivables.customer_invoice_item DROP COLUMN is_removed;
REVOKE UPDATE (invoice_date, currency, net_amount, tax_amount, gross_amount, reference_invoice_id, cancellation_reason)
  ON receivables.customer_invoice FROM erp_app;
CREATE OR REPLACE FUNCTION receivables.check_customer_invoice_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'draft' AND NEW.status = 'posted' THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'posted' AND NEW.status = 'reversed'
      AND (NEW.posting_date, NEW.payment_term_code, NEW.net_due_date, NEW.journal_entry_year, NEW.journal_entry_id)
        IS NOT DISTINCT FROM (OLD.posting_date, OLD.payment_term_code, OLD.net_due_date, OLD.journal_entry_year, OLD.journal_entry_id) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'customer invoice %: only a draft is posted and a posted document reversed, keeping what it posted with', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_invoice_posted_once';
END $$;
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_cancelled,
  DROP CONSTRAINT customer_invoice_status_check,
  ADD CONSTRAINT customer_invoice_status_check CHECK (status IN ('draft', 'posted', 'reversed')),
  DROP COLUMN cancellation_reason;
