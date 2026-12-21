-- Customer refunds (V011, ADR-0063 As built V011; ADR-0038 As built V011;
-- 03-data-model §3.26): a customer's credit balance paid back by a payment
-- run. A refund names the customer's open credit items it pays out; it is
-- requested (the items reserved in the ledger for it, so nothing else
-- clears them), then paid by a run's payment of kind refund, whose posting
-- (SAP ZP) debits the customer's items and credits the house bank, or
-- cancelled.
--
-- Expand only (06 §6.4): new tables and a permission the previous version
-- neither reads nor writes; payments.payment's kind check widened and its
-- refund check added NOT VALID (000591 validates them), a column the
-- previous version never writes; the run's index by refund is 000592.
CREATE TABLE receivables.customer_refund (
  tenant_id        uuid NOT NULL,
  id               uuid NOT NULL,
  document_number  text NOT NULL CHECK (length(document_number) BETWEEN 1 AND 40),  -- customer_refund range
  legal_entity_id  uuid NOT NULL,           -- tenancy context
  customer_id      uuid NOT NULL,           -- partner context
  currency         char(3) NOT NULL REFERENCES ref.currency,
  amount           bigint NOT NULL CHECK (amount > 0),  -- its items' credits, paid out
  payment_method   text CHECK (payment_method ~ '^[A-Z0-9]$'),  -- payments context: the company's method, or none
  reference        text CHECK (reference IS NULL OR length(trim(reference)) BETWEEN 1 AND 40),
  requested_on     date NOT NULL,           -- the company's day it was requested
  status           text NOT NULL CHECK (status IN ('requested', 'paid', 'cancelled')),
  cancel_reason    text CHECK (cancel_reason IS NULL OR length(trim(cancel_reason)) BETWEEN 1 AND 2000),
  payment_run_id   uuid,                    -- payments context: the run, its number, its payment and that payment's entry
  payment_run_number text CHECK (length(payment_run_number) BETWEEN 1 AND 40),
  payment_id       uuid,
  entry_year       smallint,
  entry_id         uuid,                    -- ledger context
  paid_on          date,
  version          integer NOT NULL DEFAULT 1,
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT customer_refund_number UNIQUE (tenant_id, legal_entity_id, document_number),
  CONSTRAINT customer_refund_cancel_reason CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
  CONSTRAINT customer_refund_paid CHECK ((status = 'paid') = (entry_id IS NOT NULL)
    AND num_nulls(payment_run_id, payment_run_number, payment_id, entry_year, entry_id, paid_on) IN (0, 6))
);
CREATE INDEX customer_refund_by_customer ON receivables.customer_refund (tenant_id, legal_entity_id, customer_id, requested_on);
CREATE INDEX customer_refund_requested ON receivables.customer_refund (tenant_id, legal_entity_id, currency) WHERE status = 'requested';
CREATE TRIGGER customer_refund_touch BEFORE UPDATE ON receivables.customer_refund FOR EACH ROW EXECUTE FUNCTION platform.touch();

-- A refund is requested first and then paid or cancelled, once; what was
-- requested and how it was paid are never rewritten. Callers read it FOR
-- UPDATE before they change it (ADR-0008).
CREATE FUNCTION receivables.check_customer_refund_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'requested' THEN
      RAISE EXCEPTION 'a customer refund is requested first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_refund_lifecycle';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.status <> NEW.status AND (OLD.status, NEW.status) NOT IN (('requested', 'paid'), ('requested', 'cancelled')) THEN
    RAISE EXCEPTION 'customer refund % cannot go from % to %', OLD.id, OLD.status, NEW.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_refund_lifecycle';
  END IF;
  IF (NEW.document_number, NEW.legal_entity_id, NEW.customer_id, NEW.currency, NEW.amount, NEW.payment_method, NEW.reference, NEW.requested_on,
      NEW.created_at, NEW.created_by)
     IS DISTINCT FROM
     (OLD.document_number, OLD.legal_entity_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.payment_method, OLD.reference, OLD.requested_on,
      OLD.created_at, OLD.created_by)
     OR (OLD.status <> 'requested' AND (NEW.payment_run_id, NEW.payment_run_number, NEW.payment_id, NEW.entry_year, NEW.entry_id, NEW.paid_on, NEW.cancel_reason)
       IS DISTINCT FROM (OLD.payment_run_id, OLD.payment_run_number, OLD.payment_id, OLD.entry_year, OLD.entry_id, OLD.paid_on, OLD.cancel_reason)) THEN
    RAISE EXCEPTION 'customer refund % is fixed once requested', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_refund_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_customer_refund_change() OWNER TO erp_owner;
CREATE TRIGGER customer_refund_change BEFORE INSERT OR UPDATE ON receivables.customer_refund
  FOR EACH ROW EXECUTE FUNCTION receivables.check_customer_refund_change();
SELECT platform.secure_table('receivables.customer_refund'::regclass);

-- The customer's open credit items a refund pays out, numbered from 1,
-- each once, with the credit it pays (positive) and its posting date (a
-- payment is not dated before it). Written with the refund, never changed.
CREATE TABLE receivables.customer_refund_item (
  tenant_id          uuid NOT NULL,
  customer_refund_id uuid NOT NULL,
  item_no            integer NOT NULL CHECK (item_no >= 1),
  fiscal_year        smallint NOT NULL,     -- ledger context: the open item
  journal_entry_id   uuid NOT NULL,
  line_no            integer NOT NULL,
  amount             bigint NOT NULL CHECK (amount > 0),
  posting_date       date NOT NULL,
  PRIMARY KEY (tenant_id, customer_refund_id, item_no),
  CONSTRAINT customer_refund_item_once UNIQUE (tenant_id, customer_refund_id, fiscal_year, journal_entry_id, line_no),
  FOREIGN KEY (tenant_id, customer_refund_id) REFERENCES receivables.customer_refund (tenant_id, id)
);
CREATE TRIGGER customer_refund_item_immutable BEFORE UPDATE OR DELETE ON receivables.customer_refund_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.customer_refund_item'::regclass);

-- Requesting a refund is its own permission (paying money out), as
-- requesting a down payment is; the run that pays it takes the payment
-- run's permissions and its release's controls.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('receivables.refund.request', 'Request and cancel refunds of customers'' credit balances', false);

-- A refund holds its items in the ledger as a payment run does: the
-- reservation's owner context takes receivables too.
ALTER TABLE ledger.item_reservation DROP CONSTRAINT item_reservation_owner_context_check;
ALTER TABLE ledger.item_reservation ADD CONSTRAINT item_reservation_owner_context_check
  CHECK (owner_context IN ('payments', 'receivables')) NOT VALID;

-- A payment run's payment of a refund: kind refund, naming the refund.
ALTER TABLE payments.payment ADD COLUMN customer_refund_id uuid;  -- receivables context
ALTER TABLE payments.payment DROP CONSTRAINT payment_kind_check;
ALTER TABLE payments.payment ADD CONSTRAINT payment_kind_check CHECK (kind IN ('items', 'down_payment', 'refund')) NOT VALID;
ALTER TABLE payments.payment ADD CONSTRAINT payment_customer_refund CHECK ((kind = 'refund') = (customer_refund_id IS NOT NULL)) NOT VALID;

-- A refund a run leaves out, with why; keyed by the refund, as a down
-- payment request's exclusion is by its request.
CREATE TABLE payments.refund_exclusion (
  tenant_id           uuid NOT NULL,
  payment_run_id      uuid NOT NULL,
  customer_refund_id  uuid NOT NULL,  -- receivables context
  customer_id         uuid NOT NULL,  -- partner context
  reason_code         text NOT NULL CHECK (reason_code IN ('customer_blocked', 'no_bank_account', 'bank_change_pending', 'bank_change_hold',
                                                           'bank_account_changed', 'item_reversed', 'item_not_open', 'no_house_bank',
                                                           'method_not_active', 'fixed_method_in_bank_run')),
  amount              bigint NOT NULL CHECK (amount > 0),
  PRIMARY KEY (tenant_id, payment_run_id, customer_refund_id),
  FOREIGN KEY (tenant_id, payment_run_id) REFERENCES payments.payment_run (tenant_id, id)
);
SELECT platform.secure_table('payments.refund_exclusion'::regclass);
