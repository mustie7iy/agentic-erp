-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000590's state by adding it back NOT VALID.
ALTER TABLE einvoicing.outgoing_einvoice
  DROP CONSTRAINT outgoing_einvoice_customer_document,
  ADD CONSTRAINT outgoing_einvoice_customer_document CHECK (customer_document IN ('customer_invoice', 'customer_down_payment')) NOT VALID;
