-- A segment holding a further characteristic is what posted lines were
-- posted with, which the previous version cannot hold: the revert is
-- refused while one exists rather than dropping it (06 §6.4).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM ledger.profitability_segment WHERE region IS NOT NULL OR sales_organization_id IS NOT NULL OR product_group IS NOT NULL) THEN
    RAISE EXCEPTION 'profitability segments with a region, sales organization or product group exist: 000605 cannot be reverted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE ledger.profitability_segment
  DROP CONSTRAINT profitability_segment_characteristics,
  ADD CONSTRAINT profitability_segment_characteristic CHECK (customer_id IS NOT NULL OR item_key IS NOT NULL),
  DROP COLUMN product_group, DROP COLUMN sales_organization_id, DROP COLUMN region;
