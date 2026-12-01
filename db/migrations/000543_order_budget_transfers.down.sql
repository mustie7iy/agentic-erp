-- Transfers, which the previous version cannot hold, are refused rather
-- than dropped (06 §6.4: a down migration loses no data): it would read a
-- transfer's change as neither a supplement nor a return and refuse its
-- kind.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.order_budget_change WHERE kind IN ('transfer_out', 'transfer_in')) THEN
    RAISE EXCEPTION 'budget transfers between internal orders exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- The checks go back to 000526's, validated.
ALTER TABLE controlling.order_budget_change
  DROP CONSTRAINT order_budget_change_year_kind,
  ADD CONSTRAINT order_budget_change_year_kind CHECK (fiscal_year IS NULL OR kind IN ('supplement', 'return')),
  DROP CONSTRAINT order_budget_change_direction,
  ADD CONSTRAINT order_budget_change_direction CHECK (kind NOT IN ('supplement', 'return')
    OR (kind = 'supplement' AND budget_before IS NOT NULL AND budget_after > budget_before)
    OR (kind = 'return' AND budget_before IS NOT NULL AND budget_after < budget_before)),
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return', 'original')),
  DROP CONSTRAINT order_budget_change_transfer_once,
  DROP CONSTRAINT order_budget_change_counterpart_other,
  DROP CONSTRAINT order_budget_change_transfer,
  DROP CONSTRAINT order_budget_change_counterpart,
  DROP COLUMN counterpart_internal_order_id,
  DROP COLUMN transfer_id;
