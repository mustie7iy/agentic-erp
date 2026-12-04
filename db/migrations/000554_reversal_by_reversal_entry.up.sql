-- migrate:no-transaction
-- T75p (ADR-0063 As built T75p; 03-data-model §3.7): the customer account
-- statement looks up, for each of a customer's lines, the reversal its
-- entry is (ledger.OpenItems.ReceivableHistory), by the reversal entry;
-- ledger.reversal's key is the original's. tenant_id leads it. Built
-- concurrently (06 §6.4); a failed build leaves an invalid index, dropped
-- by hand before the retry.
CREATE INDEX CONCURRENTLY reversal_by_reversal_entry ON ledger.reversal (tenant_id, reversal_year, reversal_entry_id);
