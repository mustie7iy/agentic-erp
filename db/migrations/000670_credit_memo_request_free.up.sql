-- A credit memo request without a billing document (V303; ADR-0067 As
-- built V303; 03-data-model §3.29): a goodwill credit a sales
-- administrator asks for a customer of a company in a currency, as
-- amounts per item each with its own description, revenue account and
-- output tax code, not against what a billing document billed. Such a
-- request names no billing document, sales order or returns order but
-- its own currency, which a request against a billing document takes
-- from that document and does not store; its items name no billing item
-- but their own description and account, and the tax code and
-- jurisdiction when they have them. Every item is of its request's kind,
-- and the triggers judging a request and its items against a posted
-- billing document leave such a request alone.
--
-- Expand (06 §6.4): NOT NULL dropped, nullable columns added, checks
-- added NOT VALID (every row satisfies them: each names its billing
-- document), which 000671 validates, the item trigger widened and a
-- foreign key from an item to its request by id alone (the composite one
-- does not hold an item without a billing document), NOT VALID too. The
-- previous version writes every request against a billing document, as
-- before, and never the new columns.
ALTER TABLE sales.credit_memo_request
  ALTER COLUMN billing_document_id DROP NOT NULL,
  ALTER COLUMN sales_order_id DROP NOT NULL,
  ADD COLUMN currency char(3),
  ADD CONSTRAINT credit_memo_request_currency_fkey FOREIGN KEY (currency) REFERENCES ref.currency NOT VALID,
  -- A request names a billing document with its sales order, whose
  -- currency is its own, or neither and its own currency; a returns order
  -- only with a billing document (the composite foreign keys hold nothing
  -- of a row with a null in them).
  ADD CONSTRAINT credit_memo_request_document CHECK (
    (billing_document_id IS NULL) = (sales_order_id IS NULL) AND (billing_document_id IS NULL) = (currency IS NOT NULL)
    AND (returns_order_id IS NULL OR billing_document_id IS NOT NULL)) NOT VALID;

-- A request is created open and, against a billing document, for a
-- posted one of its company and customer (as 000313 made it); a request
-- without one names its own company and customer, which the application
-- checks (another context's).
CREATE OR REPLACE FUNCTION sales.check_credit_memo_request() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status <> 'open' THEN
    RAISE EXCEPTION 'credit memo request %: it is created open', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_created_open';
  END IF;
  IF NEW.billing_document_id IS NOT NULL AND NOT EXISTS (SELECT FROM sales.billing_document b
      WHERE b.tenant_id = NEW.tenant_id AND b.id = NEW.billing_document_id AND b.status = 'posted'
        AND b.legal_entity_id = NEW.legal_entity_id AND b.customer_id = NEW.customer_id) THEN
    RAISE EXCEPTION 'credit memo request %: its billing document is not a posted one of its company and customer', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_memo_request_document_posted';
  END IF;
  RETURN NULL;
END $$;

ALTER TABLE sales.credit_memo_request_item
  ALTER COLUMN billing_document_id DROP NOT NULL,
  ALTER COLUMN billing_item_no DROP NOT NULL,
  ADD COLUMN description text,
  ADD COLUMN account_id uuid,        -- ledger context: the revenue account the credit memo debits
  ADD COLUMN tax_code text,          -- configuration: the output tax code the credit memo's tax is calculated with
  ADD COLUMN tax_jurisdiction text,  -- the province or emirate the code levies (ISO 3166-2)
  ADD CONSTRAINT credit_memo_request_item_request_id_fkey FOREIGN KEY (tenant_id, request_id) REFERENCES sales.credit_memo_request (tenant_id, id) NOT VALID,
  -- An item credits a billing document's item, which names what is sold,
  -- the account and the tax code, or names its own description, of 1 to
  -- 200 characters not white space alone, and account, and the tax code
  -- and jurisdiction it has.
  ADD CONSTRAINT credit_memo_request_item_basis CHECK (
    (billing_document_id IS NULL) = (billing_item_no IS NULL) AND (billing_item_no IS NULL) = (description IS NOT NULL)
    AND (billing_item_no IS NULL) = (account_id IS NOT NULL)
    AND (billing_item_no IS NULL OR (tax_code IS NULL AND tax_jurisdiction IS NULL))
    AND (description IS NULL OR (length(description) BETWEEN 1 AND 200 AND btrim(description) <> ''))
    AND (tax_jurisdiction IS NULL OR tax_code IS NOT NULL)) NOT VALID;

-- check_credit_memo_request_item as 000668 made it, an item first held to
-- its request's billing document, none for a request without one, whose
-- items nothing else limits: the amounts of a billing document's item
-- and a returns order's quantities are a billing request's.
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
