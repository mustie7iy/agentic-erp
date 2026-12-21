-- What an outgoing e-invoice's customer_invoice_id names (A005, ADR-0061
-- As built A005): a customer invoice or credit memo, as before, or a
-- customer down payment received, rendered as the tax invoice of the
-- advance under a UAE pack that issues one. Expand only (06 §6.4): a new
-- column whose default is every existing row's, its rule added NOT VALID
-- and validated by 000598.
ALTER TABLE einvoicing.outgoing_einvoice
  ADD COLUMN customer_document text NOT NULL DEFAULT 'customer_invoice',
  ADD CONSTRAINT outgoing_einvoice_customer_document CHECK (customer_document IN ('customer_invoice', 'customer_down_payment')) NOT VALID;

-- What the customer document is is part of what names it: an invalid
-- e-invoice rendered again keeps it too (000415's rule, extended).
CREATE OR REPLACE FUNCTION einvoicing.check_outgoing_einvoice() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'valid' THEN
    RAISE EXCEPTION 'outgoing e-invoice % is valid and final', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'outgoing_einvoice_final';
  END IF;
  IF (NEW.tenant_id, NEW.id, NEW.legal_entity_id, NEW.customer_invoice_id, NEW.customer_invoice_number, NEW.customer_id, NEW.kind,
      NEW.created_at, NEW.created_by, NEW.customer_document) IS DISTINCT FROM (OLD.tenant_id, OLD.id, OLD.legal_entity_id, OLD.customer_invoice_id,
      OLD.customer_invoice_number, OLD.customer_id, OLD.kind, OLD.created_at, OLD.created_by, OLD.customer_document) THEN
    RAISE EXCEPTION 'outgoing e-invoice % keeps its customer document', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'outgoing_einvoice_fixed';
  END IF;
  RETURN NEW;
END $$;
