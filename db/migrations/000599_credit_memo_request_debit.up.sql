-- A debit memo request (V302; ADR-0067 As built V302; 03-data-model
-- §3.29): a request that charges a customer more, for an upward price
-- correction, through the same resource as a credit memo request. Its
-- kind is debit_memo; every earlier request is a credit memo request. A
-- debit memo request names a billing document's items or, as V303's,
-- none, and never a returns order: what is returned is credited. It is
-- held to no billed amount, being no part of what was billed: the item
-- trigger counts only credit memo requests against a billing item's
-- amount, and asks nothing more of a debit memo request's items than
-- that they are of its billing document.
--
-- Expand (06 §6.4): a column with a constant default, which every row
-- takes, and its checks added NOT VALID (every row satisfies them),
-- which 000600 validates; the item trigger widened. The previous version
-- never writes the column and writes only credit memo requests, which
-- the default makes them. No grant: a request's kind never changes.
ALTER TABLE sales.credit_memo_request
  ADD COLUMN kind text NOT NULL DEFAULT 'credit_memo',
  ADD CONSTRAINT credit_memo_request_kind CHECK (kind IN ('credit_memo', 'debit_memo')) NOT VALID,
  -- A debit memo request is for no returns order.
  ADD CONSTRAINT credit_memo_request_debit CHECK (kind = 'credit_memo' OR returns_order_id IS NULL) NOT VALID;

-- check_credit_memo_request_item as 000597 made it, the amounts and
-- quantities a credit memo request's: a debit memo request's items are
-- held to their request's billing document alone, and the requests
-- counted against a billing item's amount are credit memo requests.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_item() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE of_returns uuid; of_document uuid; of_kind text; billed bigint; asked bigint; received numeric; taken numeric;
BEGIN
  SELECT r.returns_order_id, r.billing_document_id, r.kind INTO of_returns, of_document, of_kind FROM sales.credit_memo_request r
  WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.request_id;
  IF of_document IS DISTINCT FROM NEW.billing_document_id THEN
    RAISE EXCEPTION 'credit memo request %: item % does not name the billing document its request is for', NEW.request_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_of_document';
  END IF;
  IF of_returns IS DISTINCT FROM NEW.returns_order_id THEN
    RAISE EXCEPTION 'credit memo request %: item % does not name the returns order its request is for', NEW.request_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_of_returns_order';
  END IF;
  IF NEW.billing_document_id IS NULL OR of_kind = 'debit_memo' THEN
    RETURN NULL;
  END IF;
  SELECT b.net_amount INTO billed FROM sales.billing_document_item b
  WHERE b.tenant_id = NEW.tenant_id AND b.billing_document_id = NEW.billing_document_id AND b.item_no = NEW.billing_item_no;
  SELECT sum(i.net_amount), sum(i.quantity) FILTER (WHERE i.returns_order_id = NEW.returns_order_id) INTO asked, taken
  FROM sales.credit_memo_request_item i JOIN sales.credit_memo_request r ON r.tenant_id = i.tenant_id AND r.id = i.request_id
  WHERE i.tenant_id = NEW.tenant_id AND i.billing_document_id = NEW.billing_document_id AND i.billing_item_no = NEW.billing_item_no
    AND r.status NOT IN ('rejected', 'cancelled') AND r.kind = 'credit_memo';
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
