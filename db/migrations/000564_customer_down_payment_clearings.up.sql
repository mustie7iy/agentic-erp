-- V005 step 2 (ADR-0037 and ADR-0063 As built V005): a customer down
-- payment cleared against the final invoice, whole or in part. Each
-- clearing is one AB entry (ledger.Postings.ClearCustomerDownPayment)
-- that takes the part cleared, tax included, off the special G/L item
-- and onto the customer's ordinary account under the invoice's terms,
-- and takes back the share of the output tax the down payment bore. A
-- clearing in force is active; resetting it, the latest first, makes it
-- reset, and what it cleared is open again.
CREATE TABLE receivables.down_payment_clearing (
  tenant_id          uuid NOT NULL,
  id                 uuid NOT NULL,
  down_payment_id    uuid NOT NULL,
  invoice_id         uuid NOT NULL,
  amount             bigint NOT NULL CHECK (amount > 0),  -- tax included, in the down payment's currency
  tax_amount         bigint NOT NULL CHECK (tax_amount >= 0),
  entry_year         smallint NOT NULL,
  entry_id           uuid NOT NULL,
  posting_date       date NOT NULL,
  residual           boolean NOT NULL,  -- the entry's line 2 is what stays open of the down payment
  status             text NOT NULL CHECK (status IN ('active', 'reset')),
  reset_entry_year   smallint,
  reset_entry_id     uuid,
  version            integer NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  created_by         uuid NOT NULL,
  updated_at         timestamptz NOT NULL DEFAULT now(),
  updated_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, down_payment_id) REFERENCES receivables.down_payment (tenant_id, id),
  FOREIGN KEY (tenant_id, invoice_id) REFERENCES receivables.customer_invoice (tenant_id, id),
  CONSTRAINT down_payment_clearing_tax CHECK (tax_amount < amount),
  CONSTRAINT down_payment_clearing_reset CHECK ((status = 'reset') = (reset_entry_id IS NOT NULL)
    AND num_nulls(reset_entry_year, reset_entry_id) IN (0, 2))
);
CREATE INDEX down_payment_clearing_of ON receivables.down_payment_clearing (tenant_id, down_payment_id, created_at);
CREATE INDEX down_payment_clearing_by_invoice ON receivables.down_payment_clearing (tenant_id, invoice_id) WHERE status = 'active';
CREATE TRIGGER down_payment_clearing_touch BEFORE UPDATE ON receivables.down_payment_clearing FOR EACH ROW EXECUTE FUNCTION platform.touch();

-- The clearings in force of a down payment never take more than it, nor
-- more than its tax, and those of an invoice, with its posted credit
-- memos, never more than its gross; an
-- invoice is the down payment's company's, customer's and currency's, and
-- posted. A clearing changes only from active to reset. Callers lock the
-- down payment, then the invoice (ADR-0008), so the sums read here are
-- the committed ones.
CREATE FUNCTION receivables.check_down_payment_clearing() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  d receivables.down_payment;
  v receivables.customer_invoice;
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF OLD.status <> 'active' OR NEW.status <> 'reset' OR (NEW.down_payment_id, NEW.invoice_id, NEW.amount, NEW.tax_amount, NEW.entry_year, NEW.entry_id,
        NEW.posting_date, NEW.residual, NEW.created_at, NEW.created_by) IS DISTINCT FROM (OLD.down_payment_id, OLD.invoice_id, OLD.amount, OLD.tax_amount,
        OLD.entry_year, OLD.entry_id, OLD.posting_date, OLD.residual, OLD.created_at, OLD.created_by) THEN
      RAISE EXCEPTION 'down payment clearing % only goes from active to reset', OLD.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_clearing_fixed';
    END IF;
    RETURN NEW;
  END IF;
  IF NEW.status <> 'active' THEN
    RAISE EXCEPTION 'a down payment clearing is active first' USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_clearing_fixed';
  END IF;
  SELECT * INTO d FROM receivables.down_payment WHERE tenant_id = NEW.tenant_id AND id = NEW.down_payment_id;
  SELECT * INTO v FROM receivables.customer_invoice WHERE tenant_id = NEW.tenant_id AND id = NEW.invoice_id;
  IF d.status NOT IN ('received', 'cleared') OR v.kind <> 'invoice' OR v.status <> 'posted'
     OR (v.legal_entity_id, v.customer_id, v.currency) IS DISTINCT FROM (d.legal_entity_id, d.customer_id, d.currency) THEN
    RAISE EXCEPTION 'down payment clearing %: a received down payment and a posted invoice of its company, customer and currency', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_clearing_invoice';
  END IF;
  IF (SELECT sum(c.amount) > d.amount OR sum(c.tax_amount) > d.tax_amount FROM receivables.down_payment_clearing c
      WHERE c.tenant_id = NEW.tenant_id AND c.down_payment_id = NEW.down_payment_id AND c.status = 'active')
     OR (SELECT sum(c.amount) + (SELECT coalesce(sum(m.gross_amount), 0) FROM receivables.customer_invoice m WHERE m.tenant_id = NEW.tenant_id
          AND m.reference_invoice_id = NEW.invoice_id AND m.kind = 'credit_memo' AND m.status = 'posted') > v.gross_amount
      FROM receivables.down_payment_clearing c WHERE c.tenant_id = NEW.tenant_id AND c.invoice_id = NEW.invoice_id AND c.status = 'active') THEN
    RAISE EXCEPTION 'down payment clearing % takes more than the down payment or the invoice holds', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'down_payment_clearing_exceeds';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_down_payment_clearing() OWNER TO erp_owner;
CREATE TRIGGER down_payment_clearing_change BEFORE UPDATE ON receivables.down_payment_clearing
  FOR EACH ROW EXECUTE FUNCTION receivables.check_down_payment_clearing();
CREATE TRIGGER down_payment_clearing_insert AFTER INSERT ON receivables.down_payment_clearing
  FOR EACH ROW EXECUTE FUNCTION receivables.check_down_payment_clearing();
SELECT platform.secure_table('receivables.down_payment_clearing'::regclass);
