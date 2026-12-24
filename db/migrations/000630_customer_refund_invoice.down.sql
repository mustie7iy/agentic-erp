-- 000630 reverted: the function as 000627 made it, the column dropped.
-- Refused while a refund names a credit memo: the previous version cannot
-- hold the link, and a down migration loses no data (06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.customer_refund WHERE customer_invoice_id IS NOT NULL) THEN
    RAISE EXCEPTION 'customer refunds name credit memos; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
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
DROP INDEX receivables.customer_refund_by_invoice;
ALTER TABLE receivables.customer_refund DROP COLUMN customer_invoice_id;
