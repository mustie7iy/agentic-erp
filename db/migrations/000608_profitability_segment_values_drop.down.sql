-- migrate:no-transaction
-- Restored as 000599 created it; refused (a unique violation) while two
-- segments differ only by a further characteristic, which 000605's down
-- refuses to lose anyway.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS profitability_segment_values ON ledger.profitability_segment
  (tenant_id, coalesce(customer_id, '00000000-0000-0000-0000-000000000000'), coalesce(item_key, ''));
