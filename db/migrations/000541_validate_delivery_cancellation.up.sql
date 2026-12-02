-- Validates the checks 000540 widened or added NOT VALID (06 §6.4),
-- scanning the table without blocking writes.
ALTER TABLE shipping.outbound_delivery VALIDATE CONSTRAINT outbound_delivery_status_check;
ALTER TABLE shipping.outbound_delivery VALIDATE CONSTRAINT outbound_delivery_cancelled;
ALTER TABLE shipping.outbound_delivery VALIDATE CONSTRAINT outbound_delivery_cancellation_reason_check;
