-- A validated check cannot be marked unvalidated again: the down restores
-- 000521's state by adding the three checks back NOT VALID.
ALTER TABLE controlling.order_budget_change
  DROP CONSTRAINT order_budget_change_fiscal_year,
  ADD CONSTRAINT order_budget_change_fiscal_year CHECK (fiscal_year BETWEEN 1900 AND 2999) NOT VALID,
  DROP CONSTRAINT order_budget_change_year_kind,
  ADD CONSTRAINT order_budget_change_year_kind CHECK (fiscal_year IS NULL OR kind IN ('supplement', 'return')) NOT VALID,
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return', 'original')) NOT VALID;
