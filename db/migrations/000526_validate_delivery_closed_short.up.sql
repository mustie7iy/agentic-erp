-- Validates the checks 000525 widened or added NOT VALID (06 §6.4),
-- scanning the table without blocking writes.
ALTER TABLE shipping.outbound_delivery VALIDATE CONSTRAINT outbound_delivery_status_check;
ALTER TABLE shipping.outbound_delivery VALIDATE CONSTRAINT outbound_delivery_closed_short;
