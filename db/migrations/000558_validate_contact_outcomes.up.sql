-- Validates the checks 000557 added NOT VALID (06 §6.4).
ALTER TABLE collections.customer_contact VALIDATE CONSTRAINT customer_contact_outcome_check;
ALTER TABLE collections.customer_contact VALIDATE CONSTRAINT customer_contact_outcome_named;
