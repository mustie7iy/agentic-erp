-- Validates the check 000527 added NOT VALID (06 §6.4).
ALTER TABLE controlling.internal_order VALIDATE CONSTRAINT internal_order_type_check;
