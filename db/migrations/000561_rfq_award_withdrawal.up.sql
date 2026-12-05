-- An award withdrawn (T82j; ADR-0069 As built, plan-breadth-week2 §T82d
-- Later): a buyer withdraws an RFQ's award, with a reason, while what it
-- created can still be cancelled; that document is cancelled in the same
-- transaction, the RFQ is published again without it and its quotations
-- are recorded again, comparable and awardable to the same or another
-- supplier. Each withdrawn award is kept, insert-only: the quotation that
-- had won, the document it created and the reason recorded with it, and
-- why, when and by whom it was withdrawn; an RFQ awarded twice holds the
-- first in this history and the second on its own row.
-- Expand only: a new table, and checks that accept every move the
-- previous version makes and one more, awarded back to published, which
-- the previous version never writes (06 §6.4).
CREATE TABLE procurement.rfq_award_withdrawal (
  tenant_id              uuid NOT NULL,
  id                     uuid NOT NULL,
  rfq_id                 uuid NOT NULL,
  supplier_quotation_id  uuid NOT NULL,
  contract_id            uuid,
  purchase_order_id      uuid,
  award_reason           text,
  reason                 text NOT NULL CONSTRAINT rfq_award_withdrawal_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 500),
  withdrawn_at           timestamptz NOT NULL DEFAULT now(),
  withdrawn_by           uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- The award named exactly one document, a contract or an order.
  CONSTRAINT rfq_award_withdrawal_one_document CHECK (num_nonnulls(contract_id, purchase_order_id) = 1),
  -- A document is created by one award, so it is withdrawn once.
  CONSTRAINT rfq_award_withdrawal_contract_once UNIQUE (tenant_id, contract_id),
  CONSTRAINT rfq_award_withdrawal_order_once UNIQUE (tenant_id, purchase_order_id),
  CONSTRAINT rfq_award_withdrawal_rfq_fkey FOREIGN KEY (tenant_id, rfq_id) REFERENCES procurement.rfq (tenant_id, id),
  CONSTRAINT rfq_award_withdrawal_quotation_fkey FOREIGN KEY (tenant_id, rfq_id, supplier_quotation_id)
    REFERENCES procurement.supplier_quotation (tenant_id, rfq_id, id),
  CONSTRAINT rfq_award_withdrawal_contract_fkey FOREIGN KEY (tenant_id, contract_id) REFERENCES procurement.contract (tenant_id, id),
  CONSTRAINT rfq_award_withdrawal_order_fkey FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES procurement.purchase_order (tenant_id, id)
);
-- An RFQ's withdrawn awards in the order they were withdrawn, as its read
-- lists them.
CREATE INDEX rfq_award_withdrawal_by_rfq ON procurement.rfq_award_withdrawal (tenant_id, rfq_id, withdrawn_at, id);
CREATE TRIGGER rfq_award_withdrawal_kept BEFORE UPDATE OR DELETE ON procurement.rfq_award_withdrawal
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('procurement.rfq_award_withdrawal'::regclass);

-- A withdrawal names the RFQ's award as it stands: the RFQ is awarded to
-- this document with this reason, the quotation is its awarded one, and
-- the document is already cancelled (the application cancels it first,
-- in the same transaction). The RFQ is read FOR SHARE, so the award does
-- not change beside it. It does not check that the RFQ is published again
-- in the same transaction: a withdrawal without that leaves the RFQ
-- awarded to a cancelled document, a state the previous version already
-- reaches (a draft contract the buyer cancelled under its award), and a
-- second withdrawal of that award is refused (rfq_award_withdrawal_*_once).
CREATE FUNCTION procurement.check_rfq_award_withdrawal() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
      SELECT FROM procurement.rfq r
      JOIN procurement.supplier_quotation q ON q.tenant_id = r.tenant_id AND q.rfq_id = r.id AND q.id = NEW.supplier_quotation_id
      WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.rfq_id AND r.status = 'awarded' AND q.status = 'awarded'
        AND r.contract_id IS NOT DISTINCT FROM NEW.contract_id AND r.purchase_order_id IS NOT DISTINCT FROM NEW.purchase_order_id
        AND r.award_reason IS NOT DISTINCT FROM NEW.award_reason
      FOR SHARE OF r) THEN
    RAISE EXCEPTION 'the withdrawal of RFQ %''s award names its awarded quotation, its document and its reason', NEW.rfq_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_award_withdrawal_of_award';
  END IF;
  IF NOT EXISTS (SELECT FROM procurement.contract c WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.contract_id AND c.status = 'cancelled')
      AND NOT EXISTS (SELECT FROM procurement.purchase_order o WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.purchase_order_id AND o.status = 'cancelled') THEN
    RAISE EXCEPTION 'RFQ %''s award is withdrawn once the document it created is cancelled', NEW.rfq_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_award_withdrawal_document_cancelled';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION procurement.check_rfq_award_withdrawal() OWNER TO erp_owner;
CREATE TRIGGER rfq_award_withdrawal_of_award BEFORE INSERT ON procurement.rfq_award_withdrawal
  FOR EACH ROW EXECUTE FUNCTION procurement.check_rfq_award_withdrawal();

-- A quotation's outcome as 000297 set it, and: an outcome is undone
-- (awarded or not awarded back to recorded) only while its RFQ is awarded
-- to a document whose withdrawal is recorded, the step before the RFQ is
-- published again. Every other change of a quotation is made while its
-- RFQ is published, as before (this function now holds the check
-- check_rfq_is_published made of an update; the insert keeps that one).
CREATE OR REPLACE FUNCTION procurement.check_supplier_quotation_outcome() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  current procurement.rfq%ROWTYPE;
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'recorded' THEN
      RAISE EXCEPTION 'supplier quotation % starts as recorded', NEW.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'supplier_quotation_starts_recorded';
    END IF;
    RETURN NEW;
  END IF;
  SELECT * INTO current FROM procurement.rfq WHERE tenant_id = NEW.tenant_id AND id = NEW.rfq_id FOR SHARE;
  IF OLD.status <> 'recorded' AND NEW.status = 'recorded' THEN
    IF current.status IS DISTINCT FROM 'awarded' OR NOT EXISTS (
        SELECT FROM procurement.rfq_award_withdrawal w
        WHERE w.tenant_id = NEW.tenant_id AND w.rfq_id = NEW.rfq_id
          AND (w.contract_id = current.contract_id OR w.purchase_order_id = current.purchase_order_id)) THEN
      RAISE EXCEPTION 'supplier quotation % is % : its outcome is set once, undone only with its RFQ''s award withdrawn', OLD.id, OLD.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'supplier_quotation_outcome_withdrawn';
    END IF;
    RETURN NEW;
  END IF;
  -- In 000297's order: the outcome's rule, then its RFQ's status.
  IF OLD.status <> 'recorded' OR NEW.status NOT IN ('awarded', 'not_awarded') THEN
    RAISE EXCEPTION 'supplier quotation % is % : its outcome is set once, awarded or not awarded', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'supplier_quotation_outcome_once';
  END IF;
  IF current.status IS DISTINCT FROM 'published' THEN
    RAISE EXCEPTION 'RFQ % is not published: it takes no quotation', NEW.rfq_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'supplier_quotation_of_published_rfq';
  END IF;
  RETURN NEW;
END $$;
DROP TRIGGER supplier_quotation_outcome_of_published ON procurement.supplier_quotation;

-- check_rfq as 000371 left it, and: an awarded RFQ is published again,
-- without its document and reason (rfq_awarded_to_one_document and
-- rfq_award_reason_check), only once the withdrawal of that award is
-- recorded and every quotation of it is recorded again.
CREATE OR REPLACE FUNCTION procurement.check_rfq() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'draft' THEN
      RAISE EXCEPTION 'RFQ % starts as a draft', NEW.id USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_starts_draft';
    END IF;
    IF NEW.requisition_id IS NOT NULL AND NOT EXISTS (
        SELECT FROM procurement.requisition r
        WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.requisition_id AND r.status = 'in_sourcing'
          AND r.legal_entity_id = NEW.legal_entity_id AND r.currency = NEW.currency
        FOR SHARE) THEN
      RAISE EXCEPTION 'RFQ % is created from a requisition in sourcing, of its company and in its currency', NEW.id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_of_requisition_in_sourcing';
    END IF;
    IF NEW.requisition_id IS NOT NULL AND EXISTS (
        SELECT FROM procurement.rfq o
        WHERE o.tenant_id = NEW.tenant_id AND o.requisition_id = NEW.requisition_id AND o.id <> NEW.id AND o.status IN ('draft', 'published')) THEN
      RAISE EXCEPTION 'requisition % is sourced by one open RFQ at a time', NEW.requisition_id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_one_open_per_requisition';
    END IF;
    RETURN NEW;
  END IF;
  IF (NEW.legal_entity_id, NEW.document_number, NEW.currency, NEW.due_date, NEW.requisition_id)
      IS DISTINCT FROM (OLD.legal_entity_id, OLD.document_number, OLD.currency, OLD.due_date, OLD.requisition_id) THEN
    RAISE EXCEPTION 'RFQ % keeps its company, number, currency and due date, and its requisition', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_identity_kept';
  END IF;
  IF OLD.status IN ('cancelled', 'closed', 'order_cancelled') AND (NEW.status, NEW.closing_reason, NEW.contract_id, NEW.purchase_order_id, NEW.award_reason)
      IS DISTINCT FROM (OLD.status, OLD.closing_reason, OLD.contract_id, OLD.purchase_order_id, OLD.award_reason) THEN
    RAISE EXCEPTION 'RFQ % stays % with its reason or award', OLD.id, OLD.status USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_stays_ended';
  END IF;
  IF OLD.status = 'awarded' AND (NEW.status NOT IN ('awarded', 'order_cancelled', 'published') OR NEW.status <> 'published'
      AND (NEW.contract_id, NEW.purchase_order_id, NEW.award_reason) IS DISTINCT FROM (OLD.contract_id, OLD.purchase_order_id, OLD.award_reason)) THEN
    RAISE EXCEPTION 'RFQ % stays awarded to its contract or purchase order', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_stays_awarded';
  END IF;
  IF OLD.status = 'awarded' AND NEW.status = 'order_cancelled' AND NOT EXISTS (
      SELECT FROM procurement.purchase_order o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.purchase_order_id AND o.status = 'cancelled') THEN
    RAISE EXCEPTION 'RFQ % shows its award''s order cancelled only once that purchase order is cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_order_cancelled';
  END IF;
  IF OLD.status = 'awarded' AND NEW.status = 'published' AND (NOT EXISTS (
      SELECT FROM procurement.rfq_award_withdrawal w
      WHERE w.tenant_id = NEW.tenant_id AND w.rfq_id = NEW.id AND (w.contract_id = OLD.contract_id OR w.purchase_order_id = OLD.purchase_order_id))
      OR EXISTS (
      SELECT FROM procurement.supplier_quotation q
      WHERE q.tenant_id = NEW.tenant_id AND q.rfq_id = NEW.id AND q.status <> 'recorded')) THEN
    RAISE EXCEPTION 'RFQ % is published again only once its award''s withdrawal is recorded and each of its quotations is recorded again', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_award_withdrawn';
  END IF;
  IF OLD.status = 'published' AND NEW.status NOT IN ('published', 'awarded', 'cancelled', 'closed') THEN
    RAISE EXCEPTION 'RFQ % stays published', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_stays_published';
  END IF;
  IF OLD.status = 'draft' AND NEW.status = 'awarded' THEN
    RAISE EXCEPTION 'RFQ % is a draft: only a published RFQ is awarded', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_awarded_from_published';
  END IF;
  IF OLD.status = 'draft' AND NEW.status = 'closed' THEN
    RAISE EXCEPTION 'RFQ % is a draft: only a published RFQ is closed without an award, a draft is cancelled', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_closed_from_published';
  END IF;
  IF OLD.status = 'published' AND NEW.status IN ('cancelled', 'closed') AND EXISTS (
      SELECT FROM procurement.supplier_quotation q
      WHERE q.tenant_id = NEW.tenant_id AND q.rfq_id = NEW.id AND q.status <> 'not_awarded') THEN
    RAISE EXCEPTION 'RFQ % ends without an award: each of its quotations is not awarded first', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_ended_without_award';
  END IF;
  IF OLD.status = 'published' AND NEW.status = 'awarded' AND NOT EXISTS (
      SELECT FROM procurement.supplier_quotation q
      JOIN procurement.contract c ON c.tenant_id = q.tenant_id AND c.id = NEW.contract_id
      WHERE q.tenant_id = NEW.tenant_id AND q.rfq_id = NEW.id AND q.status = 'awarded' AND NEW.requisition_id IS NULL
        AND c.supplier_id = q.supplier_id AND c.legal_entity_id = NEW.legal_entity_id AND c.currency = NEW.currency) AND NOT EXISTS (
      SELECT FROM procurement.supplier_quotation q
      JOIN procurement.purchase_order o ON o.tenant_id = q.tenant_id AND o.id = NEW.purchase_order_id
      WHERE q.tenant_id = NEW.tenant_id AND q.rfq_id = NEW.id AND q.status = 'awarded'
        AND o.supplier_id = q.supplier_id AND o.legal_entity_id = NEW.legal_entity_id AND o.currency = NEW.currency
        AND o.requisition_id IS NOT DISTINCT FROM NEW.requisition_id) THEN
    RAISE EXCEPTION 'RFQ % is awarded to one of its quotations and a contract (not from a requisition) or a purchase order (naming its requisition) of its company, in its currency, with that quotation''s supplier', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_award_of_quotation';
  END IF;
  RETURN NEW;
END $$;

