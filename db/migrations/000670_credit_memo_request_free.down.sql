-- 000670 reverted. Refused while a credit memo request without a billing
-- document exists: the previous version cannot hold it (a down migration
-- loses no data, 06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.credit_memo_request WHERE billing_document_id IS NULL) THEN
    RAISE EXCEPTION 'credit memo requests without a billing document exist: 000670 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- check_credit_memo_request_item as 000668 made it.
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
ALTER TABLE sales.credit_memo_request_item
  DROP CONSTRAINT credit_memo_request_item_basis,
  DROP CONSTRAINT credit_memo_request_item_request_id_fkey,
  DROP COLUMN tax_jurisdiction,
  DROP COLUMN tax_code,
  DROP COLUMN account_id,
  DROP COLUMN description,
  ALTER COLUMN billing_item_no SET NOT NULL,
  ALTER COLUMN billing_document_id SET NOT NULL;
-- check_credit_memo_request as 000313 made it.
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status <> 'open' THEN
    RAISE EXCEPTION 'credit memo request %: it is created open', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_created_open';
  END IF;
  IF NOT EXISTS (SELECT FROM sales.billing_document b
      WHERE b.tenant_id = NEW.tenant_id AND b.id = NEW.billing_document_id AND b.status = 'posted'
        AND b.legal_entity_id = NEW.legal_entity_id AND b.customer_id = NEW.customer_id) THEN
    RAISE EXCEPTION 'credit memo request %: its billing document is not a posted one of its company and customer', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_document_posted';
  END IF;
  RETURN NULL;
END $$;
ALTER TABLE sales.credit_memo_request
  DROP CONSTRAINT credit_memo_request_document,
  DROP CONSTRAINT credit_memo_request_currency_fkey,
  DROP COLUMN currency,
  ALTER COLUMN sales_order_id SET NOT NULL,
  ALTER COLUMN billing_document_id SET NOT NULL;
