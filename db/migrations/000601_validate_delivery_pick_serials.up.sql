-- Validates the checks 000600 added NOT VALID (06 §6.4), scanning the
-- table without blocking writes.
ALTER TABLE shipping.outbound_delivery_pick_line VALIDATE CONSTRAINT outbound_delivery_pick_line_batch_pair;
ALTER TABLE shipping.outbound_delivery_pick_line VALIDATE CONSTRAINT outbound_delivery_pick_line_serial_numbers;
ALTER TABLE shipping.outbound_delivery_pick_line VALIDATE CONSTRAINT outbound_delivery_pick_line_tracked;
