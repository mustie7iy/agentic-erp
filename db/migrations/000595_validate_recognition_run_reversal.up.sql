-- Validates the check 000594 added NOT VALID (06 §6.4).
ALTER TABLE revenue.recognition_run VALIDATE CONSTRAINT recognition_run_reversed;
