-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS assets.asset_description_prefix;
