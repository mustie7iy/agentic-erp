-- Validates the checks 000562 changed NOT VALID (06 §6.4).
ALTER TABLE ledger.account_determination VALIDATE CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination_removal VALIDATE CONSTRAINT account_determination_removal_kept;
