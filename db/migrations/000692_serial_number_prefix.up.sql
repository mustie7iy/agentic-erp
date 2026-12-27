-- migrate:no-transaction
-- Lookup programme (ADR-0087, As built): the pick list of serial numbers
-- reads the distinct numbers that start with what was typed, in number
-- order, as 000691 does for batches.
-- Built concurrently (06 §6.4); a failed build leaves an invalid index,
-- dropped by hand before the retry.
CREATE INDEX CONCURRENTLY serial_number_prefix ON inventory.serial (tenant_id, number COLLATE "C");
