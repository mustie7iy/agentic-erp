-- Validates what 000581 added NOT VALID (06 §6.4).
ALTER TABLE controlling.plan_line VALIDATE CONSTRAINT plan_line_at_most_one_center;
