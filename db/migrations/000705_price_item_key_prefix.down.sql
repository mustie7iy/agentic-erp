-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS sales.price_item_key_prefix;
