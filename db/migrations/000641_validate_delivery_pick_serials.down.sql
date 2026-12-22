-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000640's state by adding them back NOT VALID.
ALTER TABLE shipping.outbound_delivery_pick_line
  DROP CONSTRAINT outbound_delivery_pick_line_batch_pair,
  ADD CONSTRAINT outbound_delivery_pick_line_batch_pair CHECK ((batch_id IS NULL) = (batch_number IS NULL)) NOT VALID,
  DROP CONSTRAINT outbound_delivery_pick_line_serial_numbers,
  ADD CONSTRAINT outbound_delivery_pick_line_serial_numbers CHECK (cardinality(serial_numbers) BETWEEN 1 AND 1000) NOT VALID,
  DROP CONSTRAINT outbound_delivery_pick_line_tracked,
  ADD CONSTRAINT outbound_delivery_pick_line_tracked CHECK (batch_id IS NOT NULL OR serial_numbers IS NOT NULL) NOT VALID;
