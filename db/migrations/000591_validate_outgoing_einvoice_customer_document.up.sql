-- 000590's rule, validated apart so its scan takes no lock that blocks
-- writes (06 §6.4).
ALTER TABLE einvoicing.outgoing_einvoice VALIDATE CONSTRAINT outgoing_einvoice_customer_document;
