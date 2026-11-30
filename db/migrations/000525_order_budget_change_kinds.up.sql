-- Original budgets, and supplements and returns of a fiscal year's budget
-- (T60o; ADR-0064 As built T60o).
--
-- A change of an order's budget carries its kind: `original` for a
-- PATCH, which enters or replaces the original budget (KO22 in SAP, from
-- memory), `supplement` or `return` (KO24/KO25 and KO26/KO27, from
-- memory). The PATCH's changes kept before this migration stay `set`: the
-- history is insert-only and never rewritten, and the budget's read
-- counts a `set` change as it counts an `original` one.
--
-- A supplement or return may name a fiscal year (fiscal_year): the year's
-- budget, kept with the version in controlling.order_budget_year, moves
-- by the amount and the overall budget, budget_after, with it, so the
-- years stay within the overall budget (order_budget_years_within_overall
-- holds them). A change of the overall budget alone names none, nor does
-- a PATCH's.
--
-- Expand only: a nullable column the previous version neither reads nor
-- writes, and checks the previous version's rows all pass, added NOT
-- VALID and validated by 000526 (06 §6.4).
ALTER TABLE controlling.order_budget_change
  ADD COLUMN fiscal_year smallint,
  ADD CONSTRAINT order_budget_change_fiscal_year CHECK (fiscal_year BETWEEN 1900 AND 2999) NOT VALID,
  -- Only a supplement or a return changes one year's budget.
  ADD CONSTRAINT order_budget_change_year_kind CHECK (fiscal_year IS NULL OR kind IN ('supplement', 'return')) NOT VALID,
  DROP CONSTRAINT order_budget_change_kind,
  ADD CONSTRAINT order_budget_change_kind CHECK (kind IN ('set', 'supplement', 'return', 'original')) NOT VALID;
