-- Serial numbers named at picking (V415; ADR-0083 As built V415;
-- 03-data-model §3.36). A pick line of an item of a serial-managed
-- material names the serial numbers of its units, sorted; one of a
-- material without batches names no batch. So a line names its batch by
-- id and number together or neither, one to 1000 serial numbers or none,
-- and at least one of the two, as a goods issue line does (000491).
-- Expand only (06 §6.4): columns made nullable, a nullable column the
-- previous version neither reads nor writes and checks added NOT VALID
-- (validated by 000641). V400's code (000639) reads every line's batch,
-- so it ships with V415, never beside it: a version without V415 runs on
-- a schema without serial-only lines, after 000640's down, which refuses
-- while any line names serial numbers.
ALTER TABLE shipping.outbound_delivery_pick_line
  ALTER COLUMN batch_id DROP NOT NULL,
  ALTER COLUMN batch_number DROP NOT NULL,
  ADD COLUMN serial_numbers text[],
  ADD CONSTRAINT outbound_delivery_pick_line_batch_pair CHECK ((batch_id IS NULL) = (batch_number IS NULL)) NOT VALID,
  ADD CONSTRAINT outbound_delivery_pick_line_serial_numbers CHECK (cardinality(serial_numbers) BETWEEN 1 AND 1000) NOT VALID,
  ADD CONSTRAINT outbound_delivery_pick_line_tracked CHECK (batch_id IS NOT NULL OR serial_numbers IS NOT NULL) NOT VALID;
