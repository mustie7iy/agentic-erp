-- The tax invoice of an advance, which the previous version cannot tell
-- from a customer invoice's e-invoice, is refused rather than dropped (06
-- §6.4: a down migration loses no data). The guard reads every tenant's
-- rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM einvoicing.outgoing_einvoice WHERE customer_document <> 'customer_invoice') THEN
    RAISE EXCEPTION 'outgoing e-invoices of customer down payments exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000415's rule, without the column.
CREATE OR REPLACE FUNCTION einvoicing.check_outgoing_einvoice() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'valid' THEN
    RAISE EXCEPTION 'outgoing e-invoice % is valid and final', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'outgoing_einvoice_final';
  END IF;
  IF (NEW.tenant_id, NEW.id, NEW.legal_entity_id, NEW.customer_invoice_id, NEW.customer_invoice_number, NEW.customer_id, NEW.kind,
      NEW.created_at, NEW.created_by) IS DISTINCT FROM (OLD.tenant_id, OLD.id, OLD.legal_entity_id, OLD.customer_invoice_id,
      OLD.customer_invoice_number, OLD.customer_id, OLD.kind, OLD.created_at, OLD.created_by) THEN
    RAISE EXCEPTION 'outgoing e-invoice % keeps its customer document', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'outgoing_einvoice_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE einvoicing.outgoing_einvoice
  DROP CONSTRAINT outgoing_einvoice_customer_document,
  DROP COLUMN customer_document;
