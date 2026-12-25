-- Validate 000682's rules apart, so their scans take no lock that blocks
-- writes (06 §6.4): a billing document stores its bill-to party and payer
-- both or neither, and a customer invoice names a sold-to party only
-- when entered from a source document and paid by another.
ALTER TABLE sales.billing_document VALIDATE CONSTRAINT billing_document_parties;
ALTER TABLE receivables.customer_invoice VALIDATE CONSTRAINT customer_invoice_sold_to;
