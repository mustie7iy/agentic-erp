-- A validated check cannot be marked unvalidated again: the down restores
-- 000538's state by adding the three checks back NOT VALID.
ALTER TABLE sales.sales_order
  DROP CONSTRAINT sales_order_credit_block_check,
  ADD CONSTRAINT sales_order_credit_block_check CHECK (credit_block IN ('none', 'blocked', 'released', 'rejected')) NOT VALID,
  DROP CONSTRAINT sales_order_credit_rejected,
  ADD CONSTRAINT sales_order_credit_rejected CHECK (credit_block <> 'rejected' OR status = 'cancelled') NOT VALID,
  DROP CONSTRAINT sales_order_credit_block_record,
  ADD CONSTRAINT sales_order_credit_block_record CHECK ((credit_block IN ('blocked', 'rejected')) = (credit_blocked_at IS NOT NULL)
    AND (credit_block_gross IS NULL) = (credit_block_gross_local IS NULL)
    AND (credit_block_gross IS NULL OR credit_blocked_at IS NOT NULL)
    AND credit_block_gross >= 0 AND credit_block_gross_local >= 0) NOT VALID;
