-- Contact outcomes from configuration (T76k; ADR-0065 As built T76k;
-- 03-data-model §3.27): a contact's outcome is one of the tenant's
-- configured outcomes (configuration collections.contact_outcomes), or,
-- while the tenant configures none, one of the three T76g fixed. A
-- contact keeps the outcome's code and, for a configured outcome, its
-- name as the configuration gave it then, so a later change of the name
-- or the outcome's retirement leaves the contacts recorded before as they
-- were. A contact recorded with one of the fixed outcomes keeps no name:
-- the reads give the platform's name of its code (config
-- DefaultContactOutcomes), as for every contact recorded before this
-- migration.
--
-- Expand only (06 §6.4): a nullable column the previous version neither
-- reads nor writes (each contact it records has one of the fixed
-- outcomes, without a name, which the new rules allow), and the outcome's
-- check widened to a configured code's form. The checks over the existing
-- rows are added NOT VALID and validated by 000558.
ALTER TABLE collections.customer_contact
  -- The outcome's name as the configuration gave it when the contact was recorded (1 to 60 characters, as a configured name).
  ADD COLUMN outcome_name text CONSTRAINT customer_contact_outcome_name_check CHECK (btrim(outcome_name) <> '' AND char_length(outcome_name) <= 60),
  DROP CONSTRAINT customer_contact_outcome_check,
  -- A configured outcome's code: lower case letters, digits and underscores, up to 40 (config's reason code form).
  ADD CONSTRAINT customer_contact_outcome_check CHECK (outcome ~ '^[a-z][a-z0-9_]{0,39}$') NOT VALID,
  -- Only a contact with one of T76g's fixed outcomes is without a name: the reads name those by code.
  ADD CONSTRAINT customer_contact_outcome_named CHECK (outcome_name IS NOT NULL OR outcome IN ('reached', 'not_reached', 'left_message')) NOT VALID;
