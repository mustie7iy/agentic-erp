-- A posted credit memo request cancelled (V307; ADR-0067 As built V307;
-- 03-data-model §3.29): the request moves from posted to cancelled once,
-- with the reason given, and names the reversal of its customer credit
-- memo, the date that reversal posted on and its journal entry (ledger
-- context) by year and id, all together and only when cancelled; what it
-- posted with stays. Receivables reverses the credit memo for sales, the
-- context that entered it from the request (ReverseSourced): until now
-- only a dunning notice's debit memo was reversed so (000401).
--
-- A cancelled request, as a rejected one, no longer counts against its
-- billing items' amounts nor its returns order's received quantities, so
-- the trigger judging a new request's items leaves it out too.
--
-- Expand (06 §6.4): a status more, four nullable columns, the update
-- grants cancelling needs, the triggers admitting it, and checks widened
-- or added NOT VALID, reading no row under the lock (every row satisfies
-- them: none is cancelled, no sales credit memo reversed), which 000669
-- validates. The previous version posts and decides as before and never
-- writes the new status or columns; its item trigger counted only
-- rejected requests out, which is no looser while none is cancelled.
ALTER TABLE sales.credit_memo_request
  ADD COLUMN cancellation_reason text,
  ADD COLUMN cancellation_date date,
  ADD COLUMN reversal_entry_year smallint,     -- ledger context: the reversal of the credit memo's entry
  ADD COLUMN reversal_entry_id uuid,
  DROP CONSTRAINT credit_memo_request_status_check,
  ADD CONSTRAINT credit_memo_request_status_check CHECK (status IN ('open', 'approved', 'rejected', 'posted', 'cancelled')) NOT VALID,
  -- A posted or cancelled request names its posting, credit memo and entry; no other does.
  DROP CONSTRAINT credit_memo_request_posted,
  ADD CONSTRAINT credit_memo_request_posted CHECK (
    (status IN ('posted', 'cancelled')) = (posting_date IS NOT NULL) AND (status IN ('posted', 'cancelled')) = (customer_invoice_id IS NOT NULL)
    AND (status IN ('posted', 'cancelled')) = (customer_invoice_number IS NOT NULL) AND (status IN ('posted', 'cancelled')) = (journal_entry_year IS NOT NULL)
    AND (status IN ('posted', 'cancelled')) = (journal_entry_id IS NOT NULL)) NOT VALID,
  -- A cancelled request names its reason, of 1 to 200 characters that are
  -- not white space alone (the credit memo's reversal_reason), the
  -- reversal's date, not before it posted, and its entry; no other does.
  ADD CONSTRAINT credit_memo_request_cancelled CHECK (
    (status = 'cancelled') = (cancellation_reason IS NOT NULL) AND (status = 'cancelled') = (cancellation_date IS NOT NULL)
    AND (status = 'cancelled') = (reversal_entry_year IS NOT NULL) AND (status = 'cancelled') = (reversal_entry_id IS NOT NULL)
    AND (cancellation_reason IS NULL OR (length(cancellation_reason) BETWEEN 1 AND 200 AND btrim(cancellation_reason) <> ''))
    AND (cancellation_date IS NULL OR cancellation_date >= posting_date)) NOT VALID;

-- The decision stays the only change of an open request and posting the
-- only change of an approved one; a posted request changes once more, by
-- being cancelled, keeping what it posted with, and a cancelled one never
-- changes.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' AND NEW.status = 'posted' THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'posted' AND NEW.status = 'cancelled'
      AND (NEW.posting_date, NEW.customer_invoice_id, NEW.customer_invoice_number, NEW.journal_entry_year, NEW.journal_entry_id)
        IS NOT DISTINCT FROM (OLD.posting_date, OLD.customer_invoice_id, OLD.customer_invoice_number, OLD.journal_entry_year, OLD.journal_entry_id) THEN
    RETURN NEW;
  END IF;
  IF OLD.status <> 'open' OR NEW.status NOT IN ('approved', 'rejected') THEN
    RAISE EXCEPTION 'credit memo request %: only an open one changes, by being approved or rejected, an approved one by being posted and a posted one by being cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_decided_once';
  END IF;
  RETURN NEW;
END $$;
GRANT UPDATE (cancellation_reason, cancellation_date, reversal_entry_year, reversal_entry_id) ON sales.credit_memo_request TO erp_app;

-- check_credit_memo_request_item as 000313 made it, a cancelled request
-- left out with the rejected ones.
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
    AND r.status NOT IN ('rejected', 'cancelled');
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

-- A reversed document is an invoice, credit memo or debit memo a person
-- entered (000615, V001), or a memo another context entered from its
-- document and reverses for it: a dunning notice's debit memo (T76i) or a
-- credit memo request's credit memo (V307), reversed on or after the date
-- it posted. An invoice another context entered is still corrected there.
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reversed,
  ADD CONSTRAINT customer_invoice_reversed CHECK (
    (status = 'reversed') = (reversal_entry_id IS NOT NULL)
    AND (reversal_entry_id IS NULL) = (reversal_entry_year IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_date IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_reason IS NULL)
    AND (reversal_reason IS NULL OR (length(reversal_reason) BETWEEN 1 AND 200 AND btrim(reversal_reason) <> ''))
    AND (status <> 'reversed' OR ((source_document_id IS NULL OR kind IN ('credit_memo', 'debit_memo')) AND reversal_date >= posting_date))) NOT VALID;
