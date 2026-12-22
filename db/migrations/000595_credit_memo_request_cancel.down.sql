-- 000595 reverted. Refused while a credit memo request is cancelled or a
-- credit memo entered from a source document is reversed: the previous
-- version knows neither, and the reversals' entries stay in the ledger
-- (a down migration loses no data, 06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.credit_memo_request WHERE status = 'cancelled')
      OR EXISTS (SELECT FROM receivables.customer_invoice WHERE status = 'reversed' AND kind = 'credit_memo' AND source_document_id IS NOT NULL) THEN
    RAISE EXCEPTION 'cancelled credit memo requests or reversed sales credit memos exist: 000595 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- customer_invoice_reversed as 000401 made it.
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reversed,
  ADD CONSTRAINT customer_invoice_reversed CHECK (
    (status = 'reversed') = (reversal_entry_id IS NOT NULL)
    AND (reversal_entry_id IS NULL) = (reversal_entry_year IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_date IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_reason IS NULL)
    AND (reversal_reason IS NULL OR (length(reversal_reason) BETWEEN 1 AND 200 AND btrim(reversal_reason) <> ''))
    AND (status <> 'reversed' OR (kind IN ('credit_memo', 'debit_memo') AND (source_document_id IS NULL OR kind = 'debit_memo')
      AND reversal_date >= posting_date)));
-- check_credit_memo_request_item as 000313 made it.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_item() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE of_returns uuid; billed bigint; asked bigint; received numeric; taken numeric;
BEGIN
  SELECT r.returns_order_id INTO of_returns FROM sales.credit_memo_request r WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.request_id;
  IF of_returns IS DISTINCT FROM NEW.returns_order_id THEN
    RAISE EXCEPTION 'credit memo request %: item % does not name the returns order its request is for', NEW.request_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_of_returns_order';
  END IF;
  SELECT b.net_amount INTO billed FROM sales.billing_document_item b
  WHERE b.tenant_id = NEW.tenant_id AND b.billing_document_id = NEW.billing_document_id AND b.item_no = NEW.billing_item_no;
  SELECT sum(i.net_amount), sum(i.quantity) FILTER (WHERE i.returns_order_id = NEW.returns_order_id) INTO asked, taken
  FROM sales.credit_memo_request_item i JOIN sales.credit_memo_request r ON r.tenant_id = i.tenant_id AND r.id = i.request_id
  WHERE i.tenant_id = NEW.tenant_id AND i.billing_document_id = NEW.billing_document_id AND i.billing_item_no = NEW.billing_item_no
    AND r.status <> 'rejected';
  IF asked > billed THEN
    RAISE EXCEPTION 'credit memo request %: item % of its billing document would have % credited of % billed', NEW.request_id, NEW.billing_item_no, asked, billed
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_amounts';
  END IF;
  IF NEW.returns_order_id IS NOT NULL THEN
    SELECT o.received_quantity INTO received FROM sales.returns_order_item o
    WHERE o.tenant_id = NEW.tenant_id AND o.returns_order_id = NEW.returns_order_id AND o.billing_item_no = NEW.billing_item_no;
    IF taken > received THEN
      RAISE EXCEPTION 'credit memo request %: item % of its returns order would have % credited of % received', NEW.request_id, NEW.billing_item_no, taken, received
        USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_quantities';
    END IF;
  END IF;
  RETURN NULL;
END $$;
REVOKE UPDATE (cancellation_reason, cancellation_date, reversal_entry_year, reversal_entry_id) ON sales.credit_memo_request FROM erp_app;
-- check_credit_memo_request_change as 000314 made it.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' AND NEW.status = 'posted' THEN
    RETURN NEW;
  END IF;
  IF OLD.status <> 'open' OR NEW.status NOT IN ('approved', 'rejected') THEN
    RAISE EXCEPTION 'credit memo request %: only an open one changes, by being approved or rejected, and an approved one by being posted', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_decided_once';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_cancelled,
  DROP CONSTRAINT credit_memo_request_posted,
  ADD CONSTRAINT credit_memo_request_posted CHECK (
    (status = 'posted') = (posting_date IS NOT NULL) AND (status = 'posted') = (customer_invoice_id IS NOT NULL)
    AND (status = 'posted') = (customer_invoice_number IS NOT NULL) AND (status = 'posted') = (journal_entry_year IS NOT NULL)
    AND (status = 'posted') = (journal_entry_id IS NOT NULL)),
  DROP CONSTRAINT credit_memo_request_status_check,
  ADD CONSTRAINT credit_memo_request_status_check CHECK (status IN ('open', 'approved', 'rejected', 'posted')),
  DROP COLUMN reversal_entry_id,
  DROP COLUMN reversal_entry_year,
  DROP COLUMN cancellation_date,
  DROP COLUMN cancellation_reason;
