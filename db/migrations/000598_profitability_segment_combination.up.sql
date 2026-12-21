-- migrate:no-transaction
-- One segment per combination of the five characteristics (V159), a
-- missing one included, as 000590's profitability_segment_values held it
-- for two: built concurrently (06 §6.4) before 000599 drops that index,
-- which would refuse a second region of the same customer and key.
-- Postings meet on it and find their rows by the same expressions.
CREATE UNIQUE INDEX CONCURRENTLY profitability_segment_combination ON ledger.profitability_segment
  (tenant_id, coalesce(customer_id, '00000000-0000-0000-0000-000000000000'), coalesce(item_key, ''), coalesce(region, ''),
   coalesce(sales_organization_id, '00000000-0000-0000-0000-000000000000'), coalesce(product_group, ''));
