-- Validates the checks 000525 added NOT VALID (06 §6.4).
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_fiscal_year;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_year_kind;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_kind;
