-- migrate:no-transaction
-- A receiver is named once in each segment of its cycle (T60t; ADR-0064
-- As built T60t): a cost center may receive in two segments of a cycle,
-- so this key takes the place of allocation_receiver_once, which 000569
-- drops once this key is built. Built concurrently (06 §6.4).
CREATE UNIQUE INDEX CONCURRENTLY allocation_receiver_segment_once ON controlling.allocation_receiver (tenant_id, cycle_id, segment, cost_center_id);
