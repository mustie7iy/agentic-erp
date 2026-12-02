-- The revert is refused while a quotation has been revised: the previous
-- version would read a removed item as offered, and drop the revisions'
-- record of what changed.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.quotation WHERE revision > 1) OR EXISTS (SELECT FROM sales.quotation_revision)
      OR EXISTS (SELECT FROM sales.quotation_item WHERE removed_in_revision IS NOT NULL) THEN
    RAISE EXCEPTION 'quotations have been revised: reverting would drop their revisions'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_revision) ON sales.quotation_item FROM erp_app;
DROP TRIGGER quotation_item_kept ON sales.quotation_item;
DROP TRIGGER quotation_item_change ON sales.quotation_item;
DROP FUNCTION sales.check_quotation_item_change();
CREATE TRIGGER quotation_item_immutable BEFORE UPDATE OR DELETE ON sales.quotation_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
DROP TRIGGER quotation_item_added ON sales.quotation_item;
DROP FUNCTION sales.check_quotation_item_insert();
REVOKE UPDATE (valid_until, net_amount, revision) ON sales.quotation FROM erp_app;
CREATE OR REPLACE FUNCTION sales.check_quotation_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status <> 'open' OR NEW.status NOT IN ('accepted', 'rejected') THEN
    RAISE EXCEPTION 'quotation %: only an open quotation changes, and only by being accepted or rejected', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_answered_once';
  END IF;
  RETURN NEW;
END $$;
DROP TABLE sales.quotation_revision;
ALTER TABLE sales.quotation_item DROP COLUMN removed_in_revision;
ALTER TABLE sales.quotation DROP COLUMN revision;
