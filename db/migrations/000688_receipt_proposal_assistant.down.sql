-- The revert is refused while an assistant's proposal exists: the
-- previous version's rules do not know it (06 §6.4: a down migration
-- loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.receipt_proposal WHERE rule = 'assistant') THEN
    RAISE EXCEPTION 'the assistant''s receipt proposals exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.role_permission WHERE permission_code = 'receivables.receipt.propose';
DELETE FROM ref.permission WHERE code = 'receivables.receipt.propose';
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
      NEW.signature, NEW.created_at, NEW.created_by)
     IS DISTINCT FROM
     (OLD.legal_entity_id, OLD.receipt_entry_year, OLD.receipt_entry_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.rule, OLD.confidence, OLD.reason,
      OLD.signature, OLD.created_at, OLD.created_by) THEN
    RAISE EXCEPTION 'receipt proposal %: what was proposed is not changed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'receipt_proposal_fixed';
  END IF;
  RETURN NEW;
END $$;
DROP INDEX receivables.receipt_proposal_session;
ALTER TABLE receivables.receipt_proposal
  DROP CONSTRAINT receipt_proposal_assistant,
  DROP CONSTRAINT receipt_proposal_rule_check,
  ADD CONSTRAINT receipt_proposal_rule_check CHECK (rule IN ('invoice_reference', 'payer_amount', 'payer_items', 'amount')),
  DROP COLUMN session_id;
