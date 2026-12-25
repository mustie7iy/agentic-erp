-- Expenses paid in another currency (approved list V115; ADR-0074 As
-- built V115; 03-data-model §3.9): a line of an expense report paid in
-- another currency than the company's keeps what was spent in that
-- currency and the rate, units of the company's currency per unit of it,
-- its gross amount was converted at when the report was entered: the
-- average rate valid on the line's expense date. `amount` stays the gross
-- in the report's currency, the company's, which the report posts and the
-- employee is owed; a line paid in the company's currency names none of
-- the three.
-- Expand only (06 §6.4): three nullable columns the previous version
-- neither reads nor writes; the lines stay written once with their report
-- and never changed (000329). The check and the foreign key are added
-- valid at once, as 000583's and 000675's were: they hold for every
-- existing row, whose three new columns are null, and the table is the
-- expense lines', small beside the documents', so the scan under the
-- lock is short.
ALTER TABLE payables.expense_report_line
  ADD COLUMN paid_amount   bigint,
  ADD COLUMN paid_currency char(3) CONSTRAINT expense_report_line_paid_currency_fkey REFERENCES ref.currency,
  ADD COLUMN exchange_rate numeric(28,12),
  -- What was paid in another currency is above zero, in a currency, at a rate above zero: all three or none.
  ADD CONSTRAINT expense_report_line_paid CHECK (CASE WHEN paid_currency IS NULL THEN paid_amount IS NULL AND exchange_rate IS NULL
    ELSE paid_amount IS NOT NULL AND paid_amount > 0 AND exchange_rate IS NOT NULL AND exchange_rate > 0 END);
