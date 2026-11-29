-- Partial goods issues, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data);
-- without them no outbound delivery delivers twice, so sales.delivery's
-- rule goes back. The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_partial_issue) THEN
    RAISE EXCEPTION 'partial goods issues of outbound deliveries exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE sales.delivery
  DROP CONSTRAINT delivery_material_document_once,
  ADD CONSTRAINT delivery_outbound_delivery_once UNIQUE (tenant_id, outbound_delivery_id);
-- 000471's function.
CREATE OR REPLACE FUNCTION shipping.outbound_delivery_open() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  shipment CONSTANT text[] := ARRAY['shipment_number', 'carrier_code', 'freight_amount', 'freight_currency', 'shipment_recorded_at', 'version',
    'updated_by', 'updated_at'];
  reversal CONSTANT text[] := ARRAY['status', 'goods_issue_reversal_date', 'reversal_material_document_id', 'reversal_material_document_number',
    'version', 'updated_by', 'updated_at'];
BEGIN
  IF OLD.shipment_number IS NOT NULL AND (NEW.shipment_number, NEW.carrier_code, NEW.freight_amount, NEW.freight_currency, NEW.shipment_recorded_at)
       IS DISTINCT FROM (OLD.shipment_number, OLD.carrier_code, OLD.freight_amount, OLD.freight_currency, OLD.shipment_recorded_at) THEN
    RAISE EXCEPTION 'outbound delivery %: its shipment is recorded, so it changes no more', OLD.number
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_shipment_kept';
  END IF;
  IF OLD.status <> 'created' AND NOT (OLD.shipment_number IS NULL AND NEW.shipment_number IS NOT NULL
       AND to_jsonb(NEW) - shipment = to_jsonb(OLD) - shipment)
     AND NOT (OLD.status = 'goods_issued' AND NEW.status = 'goods_issue_reversed' AND to_jsonb(NEW) - reversal = to_jsonb(OLD) - reversal) THEN
    RAISE EXCEPTION 'outbound delivery %: its goods issue is posted, so it changes no more', OLD.number
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_issued_fixed';
  END IF;
  RETURN NEW;
END $$;
DROP TABLE shipping.outbound_delivery_partial_issue_line;
DROP TRIGGER outbound_delivery_item_picked_issued ON shipping.outbound_delivery_item;
DROP TABLE shipping.outbound_delivery_partial_issue_item;
DROP FUNCTION shipping.outbound_delivery_partial_issue_picked();
DROP TABLE shipping.outbound_delivery_partial_issue;
DROP FUNCTION shipping.outbound_delivery_partial_issue_kept();
