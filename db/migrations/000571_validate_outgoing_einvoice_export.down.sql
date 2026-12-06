-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000570's state by adding them back NOT VALID.
ALTER TABLE einvoicing.outgoing_einvoice
  DROP CONSTRAINT outgoing_einvoice_type,
  ADD CONSTRAINT outgoing_einvoice_type CHECK ((kind = 'invoice' AND type_code IN ('380', '480'))
    OR (kind = 'credit_note' AND type_code IN ('381', '81'))) NOT VALID,
  DROP CONSTRAINT outgoing_einvoice_transaction_type_check,
  ADD CONSTRAINT outgoing_einvoice_transaction_type_check CHECK (transaction_type ~ '^[01]{8}$') NOT VALID;
