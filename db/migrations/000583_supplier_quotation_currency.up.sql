-- A supplier quotation in its own currency (T82k; ADR-0069 As built T82k;
-- 03-data-model §3.8): a supplier invited to an RFQ may quote in another
-- currency than the RFQ's, the currency quotations are asked in, and its
-- prices are kept in minor units of that currency. The comparison ranks
-- the quotations in the company's currency (procurement, rfq_comparison.go);
-- nothing here converts. Null is the RFQ's currency: every quotation
-- recorded before, and one a server of the previous release records
-- during a rolling upgrade, was in it.
--
-- Expand only (06 §6.4): a nullable column the release before neither
-- writes nor reads. It is set when the quotation is recorded and never
-- changed: erp_app's UPDATE grant on the table stays the columns an award
-- sets (000297), which do not include it.
ALTER TABLE procurement.supplier_quotation
  ADD COLUMN currency char(3) CONSTRAINT supplier_quotation_currency_fkey REFERENCES ref.currency;

-- An award's contract or purchase order is in the awarded quotation's
-- currency (check_rfq as 000561 left it, its rfq_award_of_quotation
-- comparing the document's currency with the quotation's instead of the
-- RFQ's): a quotation in the RFQ's currency, or one without its own,
-- keeps the rule as it was.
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
        AND c.supplier_id = q.supplier_id AND c.legal_entity_id = NEW.legal_entity_id AND c.currency = coalesce(q.currency, NEW.currency)) AND NOT EXISTS (
      SELECT FROM procurement.supplier_quotation q
      JOIN procurement.purchase_order o ON o.tenant_id = q.tenant_id AND o.id = NEW.purchase_order_id
      WHERE q.tenant_id = NEW.tenant_id AND q.rfq_id = NEW.id AND q.status = 'awarded'
        AND o.supplier_id = q.supplier_id AND o.legal_entity_id = NEW.legal_entity_id AND o.currency = coalesce(q.currency, NEW.currency)
        AND o.requisition_id IS NOT DISTINCT FROM NEW.requisition_id) THEN
    RAISE EXCEPTION 'RFQ % is awarded to one of its quotations and a contract (not from a requisition) or a purchase order (naming its requisition) of its company, in that quotation''s currency, with its supplier', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'rfq_award_of_quotation';
  END IF;
  RETURN NEW;
END $$;
