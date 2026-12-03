-- A validated check cannot be marked unvalidated again: the down restores
-- 000557's state by adding the checks back NOT VALID.
ALTER TABLE collections.customer_contact
  DROP CONSTRAINT customer_contact_outcome_check,
  ADD CONSTRAINT customer_contact_outcome_check CHECK (outcome ~ '^[a-z][a-z0-9_]{0,39}$') NOT VALID,
  DROP CONSTRAINT customer_contact_outcome_named,
  ADD CONSTRAINT customer_contact_outcome_named CHECK (outcome_name IS NOT NULL OR outcome IN ('reached', 'not_reached', 'left_message')) NOT VALID;
