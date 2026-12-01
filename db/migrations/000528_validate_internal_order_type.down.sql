-- A validated check cannot be marked unvalidated again: the down restores
-- 000527's state by adding the check back NOT VALID.
ALTER TABLE controlling.internal_order
  DROP CONSTRAINT internal_order_type_check,
  ADD CONSTRAINT internal_order_type_check CHECK (order_type ~ '^[0-9A-Z_]{1,10}$') NOT VALID;
