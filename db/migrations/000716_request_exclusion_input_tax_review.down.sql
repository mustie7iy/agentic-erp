-- Exclusions with input_tax_review_required may exist, so the narrower
-- check comes back NOT VALID: it refuses new rows, not the old.
ALTER TABLE payments.request_exclusion DROP CONSTRAINT request_exclusion_reason_code_check;
ALTER TABLE payments.request_exclusion ADD CONSTRAINT request_exclusion_reason_code_check CHECK (reason_code IN ('supplier_blocked', 'payment_blocked',
  'no_bank_account', 'bank_change_pending', 'bank_change_hold', 'tax_code_invalid', 'no_house_bank', 'bank_account_changed')) NOT VALID;
