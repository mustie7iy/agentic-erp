-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS ledger.reversal_by_reversal_entry;
