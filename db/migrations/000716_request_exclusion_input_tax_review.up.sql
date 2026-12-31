-- A payment run leaves out a down payment request that claims input tax of
-- a supplier holding a non-resident simplified registration
-- (input_tax_review_required, ADR-0088 §3): paying it would claim the tax
-- before a person reviewed it. The request names no rate, so its tax code
-- stays with tax_code_invalid alone (000182).
-- NOT VALID here, validated by 000717 (06 §6.4): every row already there
-- holds the wider check.
ALTER TABLE payments.request_exclusion DROP CONSTRAINT request_exclusion_reason_code_check;
ALTER TABLE payments.request_exclusion ADD CONSTRAINT request_exclusion_reason_code_check CHECK (reason_code IN ('supplier_blocked', 'payment_blocked',
  'no_bank_account', 'bank_change_pending', 'bank_change_hold', 'tax_code_invalid', 'no_house_bank', 'bank_account_changed',
  'input_tax_review_required')) NOT VALID;
