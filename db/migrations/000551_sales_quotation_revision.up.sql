-- A quotation revised while it is open (T78a2; ADR-0067, As built T78a2;
-- 03-data-model §3.29). Until now what was offered was fixed and the
-- customer's answer was a quotation's one change (000290). An open
-- quotation that is still valid is now revised in place, as SAP's VA22
-- changes one (from memory, for the specialist): its items' quantities,
-- items added and removed, and its validity. Each change is kept as a
-- numbered revision with what it changed, before and after, as a sales
-- order's change is (000355, 000368), and moves the quotation's revision
-- number, which is how the quotation's change rule tells a revision from
-- an answer. A removed item stays, marked with the revision that removed
-- it, its values as they were and out of the quotation's value, since the
-- application deletes no business data (000011).
--
-- Expand only (06 §6.4): a column with a default, a nullable column, a
-- table, rules the previous version's writes keep (it inserts a
-- quotation's items with it, before any revision, and answers it without
-- touching what was offered) and the grants a revision needs; the
-- previous version neither reads nor writes any of them.
ALTER TABLE sales.quotation
  ADD COLUMN revision integer NOT NULL DEFAULT 1 CONSTRAINT quotation_revision_positive CHECK (revision >= 1);

ALTER TABLE sales.quotation_item
  -- The revision that removed it: quotation_item_revised requires the quotation's next kept revision, so a number above 1.
  ADD COLUMN removed_in_revision integer CONSTRAINT quotation_item_removed_in_revision_check CHECK (removed_in_revision > 1);

-- A revision of a quotation (T78a2): numbered from 2 within its quotation
-- (the quotation as made is revision 1), with the quotation's version
-- after it, an optional reason, and what it changed with its values
-- before and after: the net value, the validity and, as a JSON array,
-- each item changed, added or removed (its number and kind of change with
-- its quantity, unit price, price unit and net value before and after,
-- the shape of a sales order change's items). Written once and never
-- changed.
CREATE TABLE sales.quotation_revision (
  tenant_id           uuid NOT NULL,
  id                  uuid NOT NULL,
  quotation_id        uuid NOT NULL,
  revision            integer NOT NULL CONSTRAINT quotation_revision_no_check CHECK (revision > 1),
  quotation_version   integer NOT NULL CONSTRAINT quotation_revision_version_check CHECK (quotation_version > 1),
  reason              text CONSTRAINT quotation_revision_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 500),
  net_amount_before   bigint NOT NULL CONSTRAINT quotation_revision_net_before_positive CHECK (net_amount_before > 0),
  net_amount_after    bigint NOT NULL CONSTRAINT quotation_revision_net_after_positive CHECK (net_amount_after > 0),
  valid_until_before  date NOT NULL,
  valid_until_after   date NOT NULL,
  items               jsonb NOT NULL CONSTRAINT quotation_revision_items_check CHECK (jsonb_typeof(items) = 'array'),
  created_at          timestamptz NOT NULL DEFAULT now(),
  created_by          uuid NOT NULL,
  created_by_name     text NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT quotation_revision_once UNIQUE (tenant_id, quotation_id, revision),
  CONSTRAINT quotation_revision_quotation_fkey FOREIGN KEY (tenant_id, quotation_id) REFERENCES sales.quotation (tenant_id, id)
);
CREATE TRIGGER quotation_revision_immutable BEFORE UPDATE OR DELETE ON sales.quotation_revision
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('sales.quotation_revision'::regclass);

-- A quotation changes only while it is open: by the customer's answer,
-- once, which leaves what was offered, its validity and its revision as
-- they are, or by a revision, which keeps it open and moves its revision
-- number by one to a revision kept in sales.quotation_revision.
CREATE OR REPLACE FUNCTION sales.check_quotation_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'open' AND NEW.status IN ('accepted', 'rejected') AND NEW.revision = OLD.revision
      AND NEW.net_amount = OLD.net_amount AND NEW.valid_until = OLD.valid_until THEN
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
GRANT UPDATE (valid_until, net_amount, revision) ON sales.quotation TO erp_app;

-- An item is written with its quotation, before any revision of it is
-- kept, or, once the quotation is revised, only in the transaction that
-- keeps its next revision, numbered after its highest item; never to a
-- quotation that is not open.
CREATE FUNCTION sales.check_quotation_item_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  q record;
BEGIN
  SELECT s.status, s.revision INTO q FROM sales.quotation s WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.quotation_id;
  IF NOT FOUND THEN
    RETURN NEW; -- the foreign key refuses an item of no quotation
  END IF;
  IF q.status = 'open' AND q.revision = 1 AND NOT EXISTS (SELECT FROM sales.quotation_revision r
      WHERE r.tenant_id = NEW.tenant_id AND r.quotation_id = NEW.quotation_id) THEN
    RETURN NEW;
  END IF;
  IF q.status <> 'open' OR NOT EXISTS (SELECT FROM sales.quotation_revision r
      WHERE r.tenant_id = NEW.tenant_id AND r.quotation_id = NEW.quotation_id AND r.revision = q.revision + 1) THEN
    RAISE EXCEPTION 'quotation % item %: an item is added to an open quotation with a kept revision', NEW.quotation_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_item_added_kept';
  END IF;
  IF NEW.item_no <= (SELECT max(i.item_no) FROM sales.quotation_item i WHERE i.tenant_id = NEW.tenant_id AND i.quotation_id = NEW.quotation_id) THEN
    RAISE EXCEPTION 'quotation % item %: an item added is numbered after the quotation''s highest', NEW.quotation_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_item_added_after';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION sales.check_quotation_item_insert() OWNER TO erp_owner;
CREATE TRIGGER quotation_item_added BEFORE INSERT ON sales.quotation_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_quotation_item_insert();

-- An item's quantity and pricing change, and it is removed, only in the
-- transaction that keeps its open quotation's next revision, which a
-- removal names; a removed item changes no more. What it names, its unit,
-- its account, its tax code and its jurisdiction never change (the grant
-- leaves them out), and it is never deleted.
CREATE FUNCTION sales.check_quotation_item_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.removed_in_revision IS NOT NULL THEN
    RAISE EXCEPTION 'quotation % item %: it is removed, so it changes no more', OLD.quotation_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_item_removed_fixed';
  END IF;
  IF NOT EXISTS (SELECT FROM sales.quotation q JOIN sales.quotation_revision r
        ON r.tenant_id = q.tenant_id AND r.quotation_id = q.id AND r.revision = q.revision + 1
      WHERE q.tenant_id = NEW.tenant_id AND q.id = NEW.quotation_id AND q.status = 'open'
        AND (NEW.removed_in_revision IS NULL OR NEW.removed_in_revision = r.revision)) THEN
    RAISE EXCEPTION 'quotation % item %: an item changes with its open quotation''s next revision kept, which a removal names', OLD.quotation_id, OLD.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'quotation_item_revised';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION sales.check_quotation_item_change() OWNER TO erp_owner;
DROP TRIGGER quotation_item_immutable ON sales.quotation_item;
CREATE TRIGGER quotation_item_change BEFORE UPDATE ON sales.quotation_item
  FOR EACH ROW EXECUTE FUNCTION sales.check_quotation_item_change();
CREATE TRIGGER quotation_item_kept BEFORE DELETE ON sales.quotation_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
GRANT UPDATE (quantity, unit_price, price_unit, price_source, conditions, net_amount, removed_in_revision) ON sales.quotation_item TO erp_app;
