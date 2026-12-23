-- 000599 reverted. Refused while a debit memo request exists: the
-- previous version cannot hold it (a down migration loses no data, 06
-- §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.credit_memo_request WHERE kind = 'debit_memo') THEN
    RAISE EXCEPTION 'debit memo requests exist: 000599 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- check_credit_memo_request_item as 000597 made it.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request_item() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE of_returns uuid; of_document uuid; billed bigint; asked bigint; received numeric; taken numeric;
BEGIN
  SELECT r.returns_order_id, r.billing_document_id INTO of_returns, of_document FROM sales.credit_memo_request r
  WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.request_id;
  IF of_document IS DISTINCT FROM NEW.billing_document_id THEN
    RAISE EXCEPTION 'credit memo request %: item % does not name the billing document its request is for', NEW.request_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_of_document';
  END IF;
  IF of_returns IS DISTINCT FROM NEW.returns_order_id THEN
    RAISE EXCEPTION 'credit memo request %: item % does not name the returns order its request is for', NEW.request_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_item_of_returns_order';
  END IF;
  IF NEW.billing_document_id IS NULL THEN
    RETURN NULL;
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

ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_debit,
  DROP CONSTRAINT credit_memo_request_kind,
  DROP COLUMN kind;
