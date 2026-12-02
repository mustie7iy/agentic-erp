-- Budget transferred between internal orders (T60r; ADR-0064 As built
-- T60r).
--
-- A transfer moves an amount of an order's budget, overall or of a
-- fiscal year's, to another order of the same company: one change of
-- each order's budget in one transaction, the sender's of kind
-- `transfer_out`, which lowers its budget as a return does, the
-- receiver's of kind `transfer_in`, which raises it as a supplement does
-- (SAP's budget transfer between a sending and a receiving order, from
-- memory: the specialist list). Both rows name the transfer
-- (transfer_id), the same on both, and the other order
-- (counterpart_internal_order_id); no other change names either.
--
-- Expand only: two nullable columns the previous version neither reads
-- nor writes, and checks and a foreign key the previous version's rows
-- all pass, added NOT VALID and validated by 000544 (06 §6.4). The
-- unique key on a transfer's side is on columns NULL in every existing
-- row.
ALTER TABLE controlling.order_budget_change
  ADD COLUMN transfer_id uuid,
  ADD COLUMN counterpart_internal_order_id uuid,
  ADD CONSTRAINT order_budget_change_counterpart FOREIGN KEY (tenant_id, counterpart_internal_order_id)
    REFERENCES controlling.internal_order (tenant_id, id) NOT VALID,
  -- A transfer's change, and only one, names its transfer and the other
  -- order, never the order itself.
  ADD CONSTRAINT order_budget_change_transfer CHECK ((kind IN ('transfer_out', 'transfer_in'))
    = (transfer_id IS NOT NULL AND counterpart_internal_order_id IS NOT NULL)) NOT VALID,
  ADD CONSTRAINT order_budget_change_counterpart_other CHECK (counterpart_internal_order_id <> internal_order_id) NOT VALID,
  -- One sending and one receiving change per transfer.
  ADD CONSTRAINT order_budget_change_transfer_once UNIQUE (tenant_id, transfer_id, kind),
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return', 'original', 'transfer_out', 'transfer_in')) NOT VALID,
  -- A supplement and a transfer in raise a budget that exists; a return
  -- and a transfer out lower one.
  DROP CONSTRAINT order_budget_change_direction,
  ADD CONSTRAINT order_budget_change_direction CHECK (kind NOT IN ('supplement', 'return', 'transfer_out', 'transfer_in')
    OR (kind IN ('supplement', 'transfer_in') AND budget_before IS NOT NULL AND budget_after > budget_before)
    OR (kind IN ('return', 'transfer_out') AND budget_before IS NOT NULL AND budget_after < budget_before)) NOT VALID,
  -- A supplement, a return and either side of a transfer may change one
  -- year's budget.
  DROP CONSTRAINT order_budget_change_year_kind,
  ADD CONSTRAINT order_budget_change_year_kind CHECK (fiscal_year IS NULL OR kind IN ('supplement', 'return', 'transfer_out', 'transfer_in')) NOT VALID;
