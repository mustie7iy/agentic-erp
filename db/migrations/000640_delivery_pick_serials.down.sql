-- Pick lines naming serial numbers, which the previous version cannot
-- hold, are refused rather than dropped (06 §6.4: a down migration loses
-- no data); every other line names its batch.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_pick_line WHERE serial_numbers IS NOT NULL) THEN
    RAISE EXCEPTION 'outbound deliveries'' picks name serial numbers; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE shipping.outbound_delivery_pick_line
  DROP CONSTRAINT outbound_delivery_pick_line_tracked,
  DROP CONSTRAINT outbound_delivery_pick_line_serial_numbers,
  DROP CONSTRAINT outbound_delivery_pick_line_batch_pair,
  DROP COLUMN serial_numbers,
  ALTER COLUMN batch_number SET NOT NULL,
  ALTER COLUMN batch_id SET NOT NULL;
