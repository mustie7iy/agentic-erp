-- Deliveries closed short, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
-- The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery WHERE status = 'closed_short') THEN
    RAISE EXCEPTION 'outbound deliveries closed short exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000515's function.
CREATE OR REPLACE FUNCTION shipping.outbound_delivery_proof_issued() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM shipping.outbound_delivery d
      WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.outbound_delivery_id AND d.status = 'goods_issued' AND NEW.received_date >= d.goods_issue_date) THEN
    RAISE EXCEPTION 'outbound delivery %: a proof of delivery is of a goods-issued delivery, received on or after its goods issue''s day', NEW.outbound_delivery_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_proof_issued';
  END IF;
  RETURN NULL;
END $$;
REVOKE UPDATE (closed_short_date) ON shipping.outbound_delivery FROM erp_app;
-- 000472's validated check: no row is closed short (the guard above).
ALTER TABLE shipping.outbound_delivery
  DROP CONSTRAINT outbound_delivery_closed_short,
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed')),
  DROP COLUMN closed_short_date;
