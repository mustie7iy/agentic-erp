-- A validated check cannot be marked unvalidated again: the down restores
-- 000533's state by adding the checks and the foreign key back NOT VALID.
ALTER TABLE controlling.order_budget_change
  DROP CONSTRAINT order_budget_change_counterpart,
  ADD CONSTRAINT order_budget_change_counterpart FOREIGN KEY (tenant_id, counterpart_internal_order_id)
    REFERENCES controlling.internal_order (tenant_id, id) NOT VALID,
  DROP CONSTRAINT order_budget_change_transfer,
  ADD CONSTRAINT order_budget_change_transfer CHECK ((kind IN ('transfer_out', 'transfer_in'))
    = (transfer_id IS NOT NULL AND counterpart_internal_order_id IS NOT NULL)) NOT VALID,
  DROP CONSTRAINT order_budget_change_counterpart_other,
  ADD CONSTRAINT order_budget_change_counterpart_other CHECK (counterpart_internal_order_id <> internal_order_id) NOT VALID,
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return', 'original', 'transfer_out', 'transfer_in')) NOT VALID,
  DROP CONSTRAINT order_budget_change_direction,
  ADD CONSTRAINT order_budget_change_direction CHECK (kind NOT IN ('supplement', 'return', 'transfer_out', 'transfer_in')
    OR (kind IN ('supplement', 'transfer_in') AND budget_before IS NOT NULL AND budget_after > budget_before)
    OR (kind IN ('return', 'transfer_out') AND budget_before IS NOT NULL AND budget_after < budget_before)) NOT VALID,
  DROP CONSTRAINT order_budget_change_year_kind,
  ADD CONSTRAINT order_budget_change_year_kind CHECK (fiscal_year IS NULL OR kind IN ('supplement', 'return', 'transfer_out', 'transfer_in')) NOT VALID;
