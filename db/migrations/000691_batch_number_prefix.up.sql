-- migrate:no-transaction
-- Lookup programme (ADR-0087, As built): the pick list of batch numbers
-- reads the tenant's distinct numbers that start with what was typed, in
-- number order, a page at a time. The number in the C collation serves
-- both the prefix (starts_with, a leakproof comparison row-level security
-- lets an index answer) and the order; batch_number_once has the material
-- before the number and serves neither.
-- Built concurrently (06 §6.4); a failed build leaves an invalid index,
-- dropped by hand before the retry.
CREATE INDEX CONCURRENTLY batch_number_prefix ON inventory.batch (tenant_id, number COLLATE "C");
