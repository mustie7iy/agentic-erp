-- Outgoing e-invoices of exports and out-of-scope supplies (V022; ADR-0061
-- As built V022; 03-data-model §3.25). A document of exempt and
-- out-of-scope lines only is a commercial invoice 480 or a credit note 81
-- (PINT AE Billing 1.0.4: UNCL1001's subset, BIS §1.5.1, IBR-151-AE), and
-- each e-invoice records its transaction type flags (BTAE-02, eight 0/1
-- flags; the last one set for an export). Expand only (06
-- §6.4): a column with a default the previous version neither reads nor
-- writes, and checks widened or added NOT VALID (validated by 000571).
ALTER TABLE einvoicing.outgoing_einvoice
  ADD COLUMN transaction_type text NOT NULL DEFAULT '00000000',
  ADD CONSTRAINT outgoing_einvoice_transaction_type_check CHECK (transaction_type ~ '^[01]{8}$') NOT VALID,
  DROP CONSTRAINT outgoing_einvoice_type,
  -- A tax invoice is 380, a commercial invoice 480; a tax credit note 381,
  -- a commercial credit note 81 (PINT AE IBT-003).
  ADD CONSTRAINT outgoing_einvoice_type CHECK ((kind = 'invoice' AND type_code IN ('380', '480'))
    OR (kind = 'credit_note' AND type_code IN ('381', '81'))) NOT VALID;
