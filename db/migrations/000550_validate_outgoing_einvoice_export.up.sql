-- Validates the checks 000549 widened or added NOT VALID (06 §6.4),
-- scanning the table without blocking writes.
ALTER TABLE einvoicing.outgoing_einvoice VALIDATE CONSTRAINT outgoing_einvoice_type;
ALTER TABLE einvoicing.outgoing_einvoice VALIDATE CONSTRAINT outgoing_einvoice_transaction_type_check;
