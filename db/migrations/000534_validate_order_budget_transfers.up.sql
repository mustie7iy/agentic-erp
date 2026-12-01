-- Validates the checks and the foreign key 000533 added NOT VALID (06 §6.4).
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_counterpart;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_transfer;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_counterpart_other;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_kind;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_direction;
ALTER TABLE controlling.order_budget_change VALIDATE CONSTRAINT order_budget_change_year_kind;
