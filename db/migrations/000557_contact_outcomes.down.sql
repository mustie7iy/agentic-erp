-- The revert is refused while a contact names its outcome: one recorded
-- with a configured outcome, whose name the previous version would drop
-- and whose code its check may refuse.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM collections.customer_contact WHERE outcome_name IS NOT NULL) THEN
    RAISE EXCEPTION 'customer contacts hold configured outcomes: reverting would drop their names'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE collections.customer_contact
  DROP CONSTRAINT customer_contact_outcome_named,
  DROP CONSTRAINT customer_contact_outcome_check,
  DROP COLUMN outcome_name,
  ADD CONSTRAINT customer_contact_outcome_check CHECK (outcome IN ('reached', 'not_reached', 'left_message'));
