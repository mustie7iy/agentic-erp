-- The expense line's country of supply, receipt tax and date of supply
-- (the V115 correction slice, product owner 2026-12-25; ADR-0074 As built
-- V115b, unsigned; 03-data-model §3.9). The currency a line was paid in
-- does not say whose tax its receipt shows, and tax worked back from the
-- amount paid is not what a receipt with a tip states. A line therefore
-- may name:
--   supply_country, supply_region  where the supply was made: a country
--                    (ISO 3166-1) and a subdivision of it (ISO 3166-2, a
--                    Canadian province); no country: the company's own;
--   supply_date      the date of supply, the line's tax date; none: its
--                    expense date;
--   receipt_tax_*    the tax its receipt shows, per component of its tax
--                    code (GST, QST), in minor units of the currency it is
--                    stated in: what the line posts as tax, in place of
--                    the calculated figure.
-- Which country is the company's, which components a code charges and how
-- far a stated tax may be from the calculated one are payables' rules,
-- checked when the report is entered and again when it is posted.
-- Expand only (06 §6.4): six nullable columns the previous version
-- neither reads nor writes; the lines stay written once with their report
-- and never changed (000329). The checks and foreign keys are added valid
-- at once, as 000687's were: they hold for every existing row, whose new
-- columns are null, and the table is the expense lines', small beside the
-- documents', so the scan under the lock is short.
ALTER TABLE payables.expense_report_line
  ADD COLUMN supply_country         char(2) CONSTRAINT expense_report_line_supply_country_fkey REFERENCES ref.country,
  ADD COLUMN supply_region          text,
  ADD COLUMN supply_date            date,
  ADD COLUMN receipt_tax_currency   char(3) CONSTRAINT expense_report_line_receipt_tax_currency_fkey REFERENCES ref.currency,
  ADD COLUMN receipt_tax_components text[],
  ADD COLUMN receipt_tax_amounts    bigint[],
  -- A region is a subdivision, in ISO 3166-2's form, of the country of supply the line names.
  ADD CONSTRAINT expense_report_line_supply_region CHECK (supply_region IS NULL
    OR (supply_country IS NOT NULL AND supply_region ~ '^[A-Z]{2}-[A-Z0-9]{1,3}$' AND left(supply_region, 3) = supply_country || '-')),
  -- A receipt's tax is stated for a tax code, in a currency, for one to ten components, each
  -- amount zero or more: all three columns or none. That a component is named once and is one the
  -- code charges is payables' check, which reads the code.
  ADD CONSTRAINT expense_report_line_receipt_tax CHECK (CASE WHEN receipt_tax_currency IS NULL
    THEN receipt_tax_components IS NULL AND receipt_tax_amounts IS NULL
    ELSE tax_code IS NOT NULL AND receipt_tax_components IS NOT NULL AND receipt_tax_amounts IS NOT NULL
      AND array_ndims(receipt_tax_components) = 1 AND array_ndims(receipt_tax_amounts) = 1
      AND cardinality(receipt_tax_components) BETWEEN 1 AND 10
      AND cardinality(receipt_tax_amounts) = cardinality(receipt_tax_components)
      AND array_position(receipt_tax_components, NULL) IS NULL AND array_position(receipt_tax_amounts, NULL) IS NULL
      AND '' <> ALL (receipt_tax_components) AND 0 <= ALL (receipt_tax_amounts) END);
