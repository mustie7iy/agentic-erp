-- Customer down payments (V005, ADR-0037 As built V005; ADR-0063 As built
-- V005; 03-data-model §3.26): an advance a customer pays before the final
-- invoice, kept as the customer's special G/L item A on the company's
-- customer_down_payment account, an alternative customer reconciliation
-- account (SAP T074, a liability), never as an ordinary payment on
-- account; its output tax where the company's tax settings charge it at
-- receipt.
--
-- Expand only (06 §6.4): a wider key check and a narrower removal check,
-- each added NOT VALID (000550 validates them; no row breaks either,
-- since no company names the new key yet); the special G/L triggers
-- accept the new key, which the previous version never writes; a new
-- table and permission the previous version neither reads nor writes.
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold):[0-9A-Z]{1,4}$') NOT VALID;

-- The customer down payment account is kept once activated, as the
-- supplier's is (000464): its lines' reversals post to it.
ALTER TABLE ledger.account_determination_removal DROP CONSTRAINT account_determination_removal_kept;
ALTER TABLE ledger.account_determination_removal ADD CONSTRAINT account_determination_removal_kept
  CHECK (key NOT IN ('gr_ir', 'down_payment', 'retained_earnings', 'customer_down_payment')) NOT VALID;

-- A line is on one of the legal entity's down payment accounts, the
-- supplier's or the customer's, exactly when it carries indicator A
-- (000078, widened to the customer's).
CREATE OR REPLACE FUNCTION ledger.check_special_gl_line() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE on_account boolean;
BEGIN
  SELECT EXISTS (SELECT FROM ledger.account_determination d WHERE d.tenant_id = NEW.tenant_id AND d.legal_entity_id = NEW.legal_entity_id
                 AND d.key IN ('down_payment', 'customer_down_payment') AND d.account_id = NEW.account_id) INTO on_account;
  IF on_account <> (NEW.special_gl IS NOT DISTINCT FROM 'A') THEN
    RAISE EXCEPTION 'line % of entry % is on the down payment account exactly when it is a down payment (special G/L A)', NEW.line_no, NEW.journal_entry_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_line_special_gl_account';
  END IF;
  RETURN NULL;
END $$;

-- Either down payment account, once determined, does not change (000078).
CREATE OR REPLACE FUNCTION ledger.check_down_payment_fixed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.key IN ('down_payment', 'customer_down_payment') AND NEW.account_id IS DISTINCT FROM OLD.account_id THEN
    RAISE EXCEPTION 'the down payment account of legal entity % cannot change once determined', OLD.legal_entity_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'account_determination_down_payment_fixed';
  END IF;
  RETURN NEW;
END $$;

-- A customer down payment: requested (SAP F-37, a noted item outside the
-- ledger), or received at once; received (SAP F-29) by the DZ entry that
-- applied the bank's receipt, which posted the special G/L item and its
-- output tax; cleared against final invoices (000551); a request
-- cancelled; a receipt reversed. Amounts are minor units of currency,
-- tax included; tax_amount is the output tax the amount includes.
-- legal_entity_id is the tenancy context's, customer_id the partner
-- context's, the entries the ledger's: no foreign key leaves the schema.
CREATE TABLE receivables.down_payment (
  tenant_id            uuid NOT NULL,
  id                   uuid NOT NULL,
  document_number      text NOT NULL CHECK (length(document_number) BETWEEN 1 AND 40),  -- customer_down_payment range
  legal_entity_id      uuid NOT NULL,
  customer_id          uuid NOT NULL,
  currency             char(3) NOT NULL REFERENCES ref.currency,
  amount               bigint NOT NULL CHECK (amount > 0),
  tax_code             text,
  tax_jurisdiction     text,
  tax_amount           bigint NOT NULL DEFAULT 0,
  due_date             date NOT NULL,
  reference            text CHECK (reference IS NULL OR length(trim(reference)) BETWEEN 1 AND 40),
  status               text NOT NULL CHECK (status IN ('requested', 'received', 'cleared', 'cancelled', 'reversed')),
  cancel_reason        text CHECK (cancel_reason IS NULL OR length(trim(cancel_reason)) BETWEEN 1 AND 2000),
  receipt_entry_year   smallint,
  receipt_entry_id     uuid,
  entry_year           smallint,
  entry_id             uuid,
  posting_date         date,
  reversal_entry_year  smallint,
  reversal_entry_id    uuid,
  reversal_reason      text CHECK (reversal_reason IS NULL OR length(trim(reversal_reason)) BETWEEN 1 AND 2000),
  version              integer NOT NULL DEFAULT 1,
  created_at           timestamptz NOT NULL DEFAULT now(),
  created_by           uuid NOT NULL,
  updated_at           timestamptz NOT NULL DEFAULT now(),
  updated_by           uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT down_payment_number UNIQUE (tenant_id, legal_entity_id, document_number),
  CONSTRAINT down_payment_tax CHECK (CASE WHEN tax_code IS NULL THEN tax_amount = 0 AND tax_jurisdiction IS NULL
    ELSE tax_amount >= 0 AND tax_amount < amount END),
  CONSTRAINT down_payment_cancel_reason CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
  CONSTRAINT down_payment_received CHECK ((status IN ('received', 'cleared', 'reversed')) = (entry_id IS NOT NULL)
    AND num_nulls(receipt_entry_year, receipt_entry_id, entry_year, entry_id, posting_date) IN (0, 5)),
  CONSTRAINT down_payment_reversed CHECK ((status = 'reversed') = (reversal_entry_id IS NOT NULL)
    AND num_nulls(reversal_entry_year, reversal_entry_id, reversal_reason) IN (0, 3))
);
CREATE INDEX down_payment_by_customer ON receivables.down_payment (tenant_id, legal_entity_id, customer_id, due_date);
CREATE INDEX down_payment_by_entry ON receivables.down_payment (tenant_id, entry_id) WHERE entry_id IS NOT NULL;
CREATE TRIGGER down_payment_touch BEFORE UPDATE ON receivables.down_payment FOR EACH ROW EXECUTE FUNCTION platform.touch();

-- A down payment moves only along its lifecycle (a change in one status,
-- a clearing's, keeps it); what was requested and how it was received are
-- never rewritten. Callers read it FOR UPDATE
-- before they change it (ADR-0008).
CREATE FUNCTION receivables.check_down_payment_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status NOT IN ('requested', 'received') THEN
      RAISE EXCEPTION 'a customer down payment is requested or received first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_lifecycle';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.status <> NEW.status AND (OLD.status, NEW.status) NOT IN (('requested', 'cancelled'), ('requested', 'received'), ('received', 'cleared'),
      ('cleared', 'received'), ('received', 'reversed')) THEN
    RAISE EXCEPTION 'customer down payment % cannot go from % to %', OLD.id, OLD.status, NEW.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_lifecycle';
  END IF;
  IF (NEW.document_number, NEW.legal_entity_id, NEW.customer_id, NEW.currency, NEW.amount, NEW.tax_code, NEW.tax_jurisdiction, NEW.tax_amount,
      NEW.due_date, NEW.reference, NEW.created_at, NEW.created_by)
     IS DISTINCT FROM
     (OLD.document_number, OLD.legal_entity_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.tax_code, OLD.tax_jurisdiction, OLD.tax_amount,
      OLD.due_date, OLD.reference, OLD.created_at, OLD.created_by)
     OR (OLD.entry_id IS NOT NULL AND (NEW.receipt_entry_year, NEW.receipt_entry_id, NEW.entry_year, NEW.entry_id, NEW.posting_date)
       IS DISTINCT FROM (OLD.receipt_entry_year, OLD.receipt_entry_id, OLD.entry_year, OLD.entry_id, OLD.posting_date)) THEN
    RAISE EXCEPTION 'customer down payment % is fixed once entered', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_down_payment_change() OWNER TO erp_owner;
CREATE TRIGGER down_payment_change BEFORE INSERT OR UPDATE ON receivables.down_payment
  FOR EACH ROW EXECUTE FUNCTION receivables.check_down_payment_change();
SELECT platform.secure_table('receivables.down_payment'::regclass);

-- Requesting a down payment from a customer is its own permission, as
-- requesting one of a supplier is (payables.down_payment.request, SAP
-- F-37's authorization); receiving, clearing and reversing take
-- receivables.payment.apply, as applying a payment does.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('receivables.down_payment.request', 'Request and cancel down payments from customers', false);
