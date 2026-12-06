-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS controlling.allocation_receiver_segment_once;
