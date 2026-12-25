-- Goodwill credits and price reductions under the company's memo rules
-- (V303b; ADR-0067 As built V303b; 03-data-model §3.29, §3.6): the
-- product owner's direction of 2026-12-23, to be confirmed by the tax
-- adviser. A goodwill credit naming no invoice posts without tax to the
-- company's goodwill expense account, the new account determination key
-- goodwill_expense. A credit memo request against a billing document
-- records the supplier's choice to credit the tax or not (credit_tax,
-- where the rules leave it optional), the date of the event it answers
-- (event_date) and, once posted, the date its tax credit note was due by
-- (tax_document_deadline).
--
-- Expand (06 §6.4): a wider key check (000661's keys and goodwill_expense) and three nullable columns with
-- their checks, all NOT VALID, reading no row under the lock (no company
-- names the key and no request the columns yet), which 000679 validates;
-- the update grant posting needs. The previous version neither reads nor
-- writes them.
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment', 'lease_modification_gain', 'lease_modification_loss',
                 'goodwill_expense')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold|write_down|write_down_allowance):[0-9A-Z]{1,4}$') NOT VALID;

ALTER TABLE sales.credit_memo_request
  ADD COLUMN credit_tax text,                  -- with_tax or without_tax: the supplier's choice where the rules leave it optional
  ADD COLUMN event_date date,                  -- the event the request answers; absent: its request date
  ADD COLUMN tax_document_deadline date,       -- once posted: the date its tax document was due by
  -- The choice is a credit memo request's against a billing document.
  ADD CONSTRAINT credit_memo_request_credit_tax CHECK (credit_tax IS NULL
    OR (credit_tax IN ('with_tax', 'without_tax') AND kind = 'credit_memo' AND billing_document_id IS NOT NULL)) NOT VALID,
  -- The event comes before the request answering it.
  ADD CONSTRAINT credit_memo_request_event_date CHECK (event_date IS NULL OR event_date <= request_date) NOT VALID,
  -- A deadline is a posted request's, never before its event.
  ADD CONSTRAINT credit_memo_request_tax_document_deadline CHECK (tax_document_deadline IS NULL
    OR (status IN ('posted', 'cancelled') AND tax_document_deadline >= coalesce(event_date, request_date))) NOT VALID;
GRANT UPDATE (tax_document_deadline) ON sales.credit_memo_request TO erp_app;
