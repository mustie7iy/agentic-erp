-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS inventory.serial_number_prefix;
