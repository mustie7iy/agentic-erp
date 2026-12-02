-- Customers assigned to collectors (T76j; ADR-0065 As built; 03-data-model
-- §3.27): a collections lead assigns a customer of a company to one
-- collector, a person who works the company's collection worklist, and
-- may remove the assignment; the worklist can then be read by collector.
-- A removed assignment is kept, with who removed it when; a customer has
-- one assignment in force per company at a time. customer_id is the
-- partner context's, legal_entity_id the tenancy context's, collector_id
-- and removed_by the identity context's: no foreign key leaves the schema
-- (02 §2.1). The collector is named by id alone: no person's name is kept.
-- Nothing is posted or sent.
-- Expand only (06 §6.4): a new table and a permission, which the previous
-- version neither reads nor writes.
CREATE TABLE collections.collector_assignment (
  tenant_id         uuid NOT NULL,
  id                uuid NOT NULL,
  legal_entity_id   uuid NOT NULL,     -- tenancy context
  customer_id       uuid NOT NULL,     -- partner context
  customer_number   text NOT NULL CONSTRAINT collector_assignment_customer_number_check CHECK (length(customer_number) BETWEEN 1 AND 40),
  collector_id      uuid NOT NULL,     -- identity context
  removed_at        timestamptz,
  removed_by        uuid,              -- identity context
  version           integer NOT NULL DEFAULT 1 CONSTRAINT collector_assignment_version_check CHECK (version >= 1),
  created_at        timestamptz NOT NULL DEFAULT now(),
  created_by        uuid NOT NULL,
  updated_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A removed assignment has when and by whom.
  CONSTRAINT collector_assignment_removed_check CHECK ((removed_at IS NULL) = (removed_by IS NULL))
);
CREATE TRIGGER collector_assignment_touch BEFORE UPDATE ON collections.collector_assignment FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- One assignment in force per customer and company, whether a second
-- comes after the first or races it; the worklist reads a page's
-- customers' collectors over it.
CREATE UNIQUE INDEX collector_assignment_one_in_force ON collections.collector_assignment (tenant_id, legal_entity_id, customer_id)
  WHERE removed_at IS NULL;
-- A collector's customers in a company: the worklist filtered by collector.
CREATE INDEX collector_assignment_by_collector ON collections.collector_assignment (tenant_id, legal_entity_id, collector_id)
  WHERE removed_at IS NULL;
-- The list: the tenant's assignments, the latest first, in the order its pages are read.
CREATE INDEX collector_assignment_by_created_at ON collections.collector_assignment (tenant_id, created_at, id);
SELECT platform.secure_table('collections.collector_assignment'::regclass);

-- An assignment is removed once; a removed one is not changed. Its
-- company, customer and collector stay (the grant names the columns a
-- removal sets), and none is deleted.
CREATE FUNCTION collections.check_collector_assignment_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.removed_at IS NOT NULL THEN
    RAISE EXCEPTION 'collector assignment %: a removed assignment is not changed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'collector_assignment_removed_once';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION collections.check_collector_assignment_change() OWNER TO erp_owner;
CREATE TRIGGER collector_assignment_removed_once BEFORE UPDATE ON collections.collector_assignment
  FOR EACH ROW EXECUTE FUNCTION collections.check_collector_assignment_change();
REVOKE UPDATE ON collections.collector_assignment FROM erp_app;
GRANT UPDATE (removed_at, removed_by, version, updated_by) ON collections.collector_assignment TO erp_app;

-- Assigning customers to collectors and removing the assignments (ADR-0065
-- As built, T76j); they are read with collections.worklist.read.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('collections.collector.assign', 'Assign customers to collectors and remove the assignments', false);
