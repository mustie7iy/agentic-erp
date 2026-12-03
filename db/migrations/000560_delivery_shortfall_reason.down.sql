-- Deliveries closed short with a reason or a note, which the previous
-- version cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data). The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery WHERE shortfall_reason_code IS NOT NULL OR shortfall_note IS NOT NULL) THEN
    RAISE EXCEPTION 'outbound deliveries closed short with a reason exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (shortfall_reason_code, shortfall_reason, shortfall_note) ON shipping.outbound_delivery FROM erp_app;
ALTER TABLE shipping.outbound_delivery
  DROP CONSTRAINT outbound_delivery_shortfall_reason,
  DROP COLUMN shortfall_note,
  DROP COLUMN shortfall_reason,
  DROP COLUMN shortfall_reason_code;
