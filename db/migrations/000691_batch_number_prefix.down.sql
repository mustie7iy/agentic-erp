-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS inventory.batch_number_prefix;
