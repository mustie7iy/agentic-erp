-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS procurement.catalog_item_key_prefix;
