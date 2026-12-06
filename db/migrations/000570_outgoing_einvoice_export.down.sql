-- Commercial invoices and credit notes (480, 81), which the previous
-- version cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data); the transaction type flags are dropped only
-- while every e-invoice has none set, as the previous version renders
-- them. The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM einvoicing.outgoing_einvoice WHERE type_code IN ('480', '81') OR transaction_type <> '00000000') THEN
    RAISE EXCEPTION 'outgoing e-invoices of type 480 or 81, or with transaction type flags, exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000415's validated check: no row is 480 or 81 (the guard above).
ALTER TABLE einvoicing.outgoing_einvoice
  DROP CONSTRAINT outgoing_einvoice_type,
  ADD CONSTRAINT outgoing_einvoice_type CHECK ((kind = 'invoice' AND type_code = '380') OR (kind = 'credit_note' AND type_code = '381')),
  DROP CONSTRAINT outgoing_einvoice_transaction_type_check,
  DROP COLUMN transaction_type;
