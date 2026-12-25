-- The output tax shown on a quotation (V244; ADR-0067, As built V244;
-- 03-data-model §3.29), as SAP's VA21 shows a quotation's tax beside its
-- net value (from memory, for the specialist). A quotation keeps the
-- output tax of its items as it was calculated when it was made and at
-- each revision: the calculator's (internal/tax) over the items that
-- carry a tax code, on the day its items are priced (its pricing date,
-- else its date), rounded as the company's tax settings say, which is how a sales order's value with its tax is
-- calculated for the customer's credit (ADR-0066, As built T77b). Kept
-- rather than calculated on each read, so the quotation shows the tax
-- the customer was given even after a tax code's configuration changes.
-- A quotation made before V244 has none until a revision calculates it.
-- The tax keeps the revision it was calculated at: it is shown only while
-- that is the quotation's revision, so a revision the previous version
-- writes during a rolling release, which leaves the tax as it was, hides
-- it until the next revision rather than showing it beside a net value it
-- was not calculated on.
--
-- Expand only (06 §6.4): nullable columns the previous version neither
-- reads nor writes (each quotation it makes or revises leaves them as
-- they are), the quotation's change rule extended so the customer's
-- answer leaves the tax as it was, and the grant a revision needs.
ALTER TABLE sales.quotation
  ADD COLUMN tax_amount bigint CONSTRAINT quotation_tax_not_negative CHECK (tax_amount >= 0),
  ADD COLUMN tax_revision integer,
  ADD CONSTRAINT quotation_tax_revision CHECK ((tax_amount IS NULL) = (tax_revision IS NULL) AND tax_revision BETWEEN 1 AND revision);

-- A quotation changes only while it is open: by the customer's answer,
-- once, which leaves what was offered, its validity, its revision and its
-- tax as they are, or by a revision, which keeps it open and moves its
-- revision number by one to a revision kept in sales.quotation_revision
-- (000551), and may calculate its tax again.
CREATE OR REPLACE FUNCTION sales.check_quotation_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'open' AND NEW.status IN ('accepted', 'rejected') AND NEW.revision = OLD.revision
      AND NEW.net_amount = OLD.net_amount AND NEW.valid_until = OLD.valid_until
      AND NEW.tax_amount IS NOT DISTINCT FROM OLD.tax_amount AND NEW.tax_revision IS NOT DISTINCT FROM OLD.tax_revision THEN
    RETURN NEW;
  END IF;
  IF OLD.status = 'open' AND NEW.status = 'open' AND NEW.revision = OLD.revision + 1
      AND EXISTS (SELECT FROM sales.quotation_revision r
        WHERE r.tenant_id = NEW.tenant_id AND r.quotation_id = NEW.id AND r.revision = NEW.revision) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'quotation %: only an open quotation changes, by being accepted or rejected, or by a revision kept', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_answered_once';
END $$;
GRANT UPDATE (tax_amount, tax_revision) ON sales.quotation TO erp_app;
