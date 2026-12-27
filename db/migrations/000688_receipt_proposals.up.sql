-- Receipt proposals (approved list V008, slice A; ADR-0063 As built V008;
-- 03-data-model §3.26): for a receipt waiting on a house bank's incoming
-- payments clearing account (the credit a bank statement line matched as
-- incoming posted, ADR-0047), the customer and the customer's open items
-- the receipt pays, as rules found them, with the rule, its reason and a
-- confidence class. A proposal posts nothing: a person accepts it, which
-- applies the receipt through the incoming payment's application
-- (receivables.incoming_payment), or rejects it with a reason; one that
-- the receipt's application by hand overtakes is superseded.
--
-- Expand only (06 §6.4): two tables the previous version neither reads
-- nor writes.
CREATE TABLE receivables.receipt_proposal (
  tenant_id           uuid NOT NULL,
  id                  uuid NOT NULL,
  legal_entity_id     uuid NOT NULL,           -- tenancy context
  receipt_entry_year  smallint NOT NULL,       -- ledger context: the receipt's journal entry
  receipt_entry_id    uuid NOT NULL,
  customer_id         uuid NOT NULL,           -- partner context: whose items it pays
  currency            char(3) NOT NULL REFERENCES ref.currency,  -- the receipt's
  amount              bigint NOT NULL CONSTRAINT receipt_proposal_amount_check CHECK (amount > 0),  -- the receipt's, which the items add up to
  rule                text NOT NULL CONSTRAINT receipt_proposal_rule_check CHECK (rule IN ('invoice_reference', 'payer_amount', 'payer_items', 'amount')),
  confidence          text NOT NULL CONSTRAINT receipt_proposal_confidence_check CHECK (confidence IN ('high', 'medium', 'low')),
  reason              text NOT NULL CONSTRAINT receipt_proposal_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 1000),
  signature           text NOT NULL CONSTRAINT receipt_proposal_signature_check CHECK (signature ~ '^[0-9a-f]{64}$'),  -- of the customer and the items: a rejected one is not proposed again
  status              text NOT NULL CONSTRAINT receipt_proposal_status_check CHECK (status IN ('open', 'accepted', 'rejected', 'superseded')),
  incoming_payment_id uuid,                    -- the application an accepted proposal made
  decision_reason     text CONSTRAINT receipt_proposal_decision_reason_check CHECK (btrim(decision_reason) <> '' AND length(decision_reason) <= 2000),
  decided_at          timestamptz,
  decided_by          uuid,
  version             integer NOT NULL DEFAULT 1,
  created_at          timestamptz NOT NULL DEFAULT now(),
  created_by          uuid NOT NULL,
  updated_at          timestamptz NOT NULL DEFAULT now(),
  updated_by          uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- An open proposal is undecided; a decided one says when and by whom; an accepted one alone names its application, a rejected one alone its reason.
  CONSTRAINT receipt_proposal_decided CHECK ((status = 'open') = (decided_at IS NULL) AND (decided_at IS NULL) = (decided_by IS NULL)
    AND (status = 'accepted') = (incoming_payment_id IS NOT NULL) AND (status = 'rejected') = (decision_reason IS NOT NULL)),
  CONSTRAINT receipt_proposal_payment_fkey FOREIGN KEY (tenant_id, incoming_payment_id) REFERENCES receivables.incoming_payment (tenant_id, id)
);
-- One open proposal per receipt: what a person is asked to decide.
CREATE UNIQUE INDEX receipt_proposal_open ON receivables.receipt_proposal (tenant_id, receipt_entry_year, receipt_entry_id) WHERE status = 'open';
-- A receipt's proposals, and a company's by status in the order they were made (the list).
CREATE INDEX receipt_proposal_by_receipt ON receivables.receipt_proposal (tenant_id, receipt_entry_year, receipt_entry_id);
CREATE INDEX receipt_proposal_by_company ON receivables.receipt_proposal (tenant_id, legal_entity_id, created_at, id);
CREATE INDEX receipt_proposal_by_payment ON receivables.receipt_proposal (tenant_id, incoming_payment_id) WHERE incoming_payment_id IS NOT NULL;
CREATE TRIGGER receipt_proposal_touch BEFORE UPDATE ON receivables.receipt_proposal FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('receivables.receipt_proposal'::regclass);

-- A proposal is made open and decided once: accepted, rejected or
-- superseded; what was proposed is never rewritten, and a decided
-- proposal is fixed, for the tables' owner too. Callers read it FOR
-- UPDATE before they decide it (ADR-0008). Nothing is deleted.
CREATE FUNCTION receivables.check_receipt_proposal_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'open' THEN
      RAISE EXCEPTION 'a receipt proposal is made open, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'receipt_proposal_lifecycle';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.status <> 'open' OR NEW.status = 'open' THEN
    RAISE EXCEPTION 'receipt proposal % is % and is decided once', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'receipt_proposal_lifecycle';
  END IF;
  IF (NEW.legal_entity_id, NEW.receipt_entry_year, NEW.receipt_entry_id, NEW.customer_id, NEW.currency, NEW.amount, NEW.rule, NEW.confidence, NEW.reason,
      NEW.signature, NEW.created_at, NEW.created_by)
     IS DISTINCT FROM
     (OLD.legal_entity_id, OLD.receipt_entry_year, OLD.receipt_entry_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.rule, OLD.confidence, OLD.reason,
      OLD.signature, OLD.created_at, OLD.created_by) THEN
    RAISE EXCEPTION 'receipt proposal %: what was proposed is not changed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'receipt_proposal_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_receipt_proposal_change() OWNER TO erp_owner;
CREATE TRIGGER receipt_proposal_lifecycle BEFORE INSERT OR UPDATE ON receivables.receipt_proposal
  FOR EACH ROW EXECUTE FUNCTION receivables.check_receipt_proposal_change();

-- The customer's open items a proposal names, in the order the receipt
-- would be applied to them: each a line of a journal entry (ledger
-- context) with what was open of it, in the receipt's currency, when it
-- was proposed. Written with their proposal; insert-only.
CREATE TABLE receivables.receipt_proposal_item (
  tenant_id         uuid NOT NULL,
  proposal_id       uuid NOT NULL,
  item_no           integer NOT NULL CONSTRAINT receipt_proposal_item_no_check CHECK (item_no BETWEEN 1 AND 999),
  fiscal_year       smallint NOT NULL,
  journal_entry_id  uuid NOT NULL,
  line_no           integer NOT NULL CONSTRAINT receipt_proposal_item_line_check CHECK (line_no > 0),
  amount            bigint NOT NULL CONSTRAINT receipt_proposal_item_amount_check CHECK (amount <> 0),  -- open when proposed: an invoice's above zero, a credit's below
  PRIMARY KEY (tenant_id, proposal_id, item_no),
  CONSTRAINT receipt_proposal_item_once UNIQUE (tenant_id, proposal_id, fiscal_year, journal_entry_id, line_no),
  CONSTRAINT receipt_proposal_item_proposal_fkey FOREIGN KEY (tenant_id, proposal_id) REFERENCES receivables.receipt_proposal (tenant_id, id)
);
CREATE TRIGGER receipt_proposal_item_immutable BEFORE UPDATE OR DELETE ON receivables.receipt_proposal_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.receipt_proposal_item'::regclass);
