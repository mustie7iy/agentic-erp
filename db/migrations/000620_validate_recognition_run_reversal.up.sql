-- Validates the check 000619 added NOT VALID (06 §6.4).
ALTER TABLE revenue.recognition_run VALIDATE CONSTRAINT recognition_run_reversed;
