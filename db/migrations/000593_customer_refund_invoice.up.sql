-- A refund of a credit memo names the memo (V015, ADR-0063 As built V015):
-- a nullable column the previous version never writes (expand only, 06
-- §6.4), fixed once requested as the rest of what was requested. Within
-- one tenant, the memo is the refund's customer's in its company, as the
-- application reads it (no lock: the memo is not changed, and the ledger's
-- reservation of its credit refuses a second refund); the receivables tables
-- are one context's, so the foreign key holds it (validated at once: every
-- existing refund names none).
ALTER TABLE receivables.customer_refund ADD COLUMN customer_invoice_id uuid;
ALTER TABLE receivables.customer_refund ADD CONSTRAINT customer_refund_invoice_fkey
  FOREIGN KEY (tenant_id, customer_invoice_id) REFERENCES receivables.customer_invoice (tenant_id, id);
CREATE INDEX customer_refund_by_invoice ON receivables.customer_refund (tenant_id, customer_invoice_id) WHERE customer_invoice_id IS NOT NULL;

CREATE OR REPLACE FUNCTION receivables.check_customer_refund_change() RETURNS trigger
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
      NEW.created_at, NEW.created_by, NEW.customer_invoice_id)
     IS DISTINCT FROM
     (OLD.document_number, OLD.legal_entity_id, OLD.customer_id, OLD.currency, OLD.amount, OLD.payment_method, OLD.reference, OLD.requested_on,
      OLD.created_at, OLD.created_by, OLD.customer_invoice_id)
     OR (OLD.status <> 'requested' AND (NEW.payment_run_id, NEW.payment_run_number, NEW.payment_id, NEW.entry_year, NEW.entry_id, NEW.paid_on, NEW.cancel_reason)
       IS DISTINCT FROM (OLD.payment_run_id, OLD.payment_run_number, OLD.payment_id, OLD.entry_year, OLD.entry_id, OLD.paid_on, OLD.cancel_reason)) THEN
    RAISE EXCEPTION 'customer refund % is fixed once requested', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'customer_refund_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_customer_refund_change() OWNER TO erp_owner;
