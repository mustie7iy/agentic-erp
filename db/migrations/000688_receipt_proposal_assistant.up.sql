-- The assistant's receipt proposals (approved list V008, second half;
-- ADR-0063 As built V008, the assistant; 03-data-model §3.26). For a
-- receipt the matching rules leave unmatched, the receipt matching agent
-- proposes, in one of its sessions (agents context), the customer and the
-- customer's open items the receipt pays, through the proposal records
-- 000687 made: a proposal of rule `assistant` naming its session, with
-- the agent's reason and confidence class. It posts nothing; a person
-- accepts or rejects it as any proposal.
--
-- Expand only (06 §6.4): a nullable column the previous version neither
-- reads nor writes, and one more value of `rule`, which it reads as text.
ALTER TABLE receivables.receipt_proposal
  ADD COLUMN session_id uuid,  -- agents context: the session whose agent proposed it
  DROP CONSTRAINT receipt_proposal_rule_check,
  ADD CONSTRAINT receipt_proposal_rule_check CHECK (rule IN ('invoice_reference', 'payer_amount', 'payer_items', 'amount', 'assistant')),
  -- The assistant's proposal names its session; a rule's names none.
  ADD CONSTRAINT receipt_proposal_assistant CHECK ((rule = 'assistant') = (session_id IS NOT NULL));
-- A session proposes once per receipt: the same proposal again finds it.
CREATE UNIQUE INDEX receipt_proposal_session ON receivables.receipt_proposal (tenant_id, session_id, receipt_entry_year, receipt_entry_id)
  WHERE session_id IS NOT NULL;

-- What was proposed is never rewritten: the session is part of it.
CREATE OR REPLACE FUNCTION receivables.check_receipt_proposal_change() RETURNS trigger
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
      NEW.signature, NEW.session_id, NEW.created_at, NEW.created_by)
     IS DISTINCT FROM
     (OLD.legal_entity_id, OLD.receipt_entry_year, OLD.receipt_entry_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.rule, OLD.confidence, OLD.reason,
      OLD.signature, OLD.session_id, OLD.created_at, OLD.created_by) THEN
    RAISE EXCEPTION 'receipt proposal %: what was proposed is not changed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'receipt_proposal_fixed';
  END IF;
  RETURN NEW;
END $$;

-- Proposing a receipt's match and reading the receipt and the open
-- customer items it may pay: what the receipt matching agent holds, and
-- all it holds in receivables. No role is given it here: a tenant's
-- administrator grants it to the agent's role. Deciding a proposal is
-- receivables.payment.apply, a person's.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('receivables.receipt.propose', 'Read a receipt the matching rules left unmatched with the open customer items it may pay, and propose its match for a person to decide (the receipt matching agent)', false);
