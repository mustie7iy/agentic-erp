-- A validated constraint cannot be marked unvalidated again: the down
-- restores 000605's state by adding the checks back NOT VALID.
ALTER TABLE ledger.profitability_segment
  DROP CONSTRAINT profitability_segment_region_check,
  ADD CONSTRAINT profitability_segment_region_check CHECK (region ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$') NOT VALID,
  DROP CONSTRAINT profitability_segment_product_group_check,
  ADD CONSTRAINT profitability_segment_product_group_check CHECK (product_group ~ '^[A-Z0-9_-]{1,9}$') NOT VALID,
  DROP CONSTRAINT profitability_segment_characteristics,
  ADD CONSTRAINT profitability_segment_characteristics CHECK (customer_id IS NOT NULL OR item_key IS NOT NULL OR region IS NOT NULL
    OR sales_organization_id IS NOT NULL OR product_group IS NOT NULL) NOT VALID;
