-- Employees submit their own expense reports (V111, ADR-0074 As built
-- V111a; 03-data-model §3.9). An administrator of expenses names, per
-- company, the person who is an employee: the person signs in and
-- submits reports whose employee is always that one, never another.
-- The report is created `submitted`, marked as the employee's own
-- (submitted_by_employee), and is posted once as an entered one is.
-- employee_id is the partner context's, legal_entity_id the tenancy
-- context's, principal_id and removed_by the identity context's: no
-- foreign key leaves the schema (02 §2.1). No person's name is kept.
-- Expand only (06 §6.4): a new table, a new column whose default is every
-- existing row's, the report's status rule widened (added NOT VALID,
-- validated by 000649) and two permissions; the previous version neither
-- reads nor writes any of them, and reads a submitted report's status as
-- the open enumeration it is.
CREATE TABLE payables.expense_employee (
  tenant_id         uuid NOT NULL,
  id                uuid NOT NULL,
  legal_entity_id   uuid NOT NULL,     -- tenancy context
  principal_id      uuid NOT NULL,     -- identity context: the person who signs in
  employee_id       uuid NOT NULL,     -- partner context: a business partner with the supplier role
  employee_number   text NOT NULL CONSTRAINT expense_employee_number_check CHECK (length(employee_number) BETWEEN 1 AND 40),
  removed_at        timestamptz,
  removed_by        uuid,              -- identity context
  version           integer NOT NULL DEFAULT 1 CONSTRAINT expense_employee_version_check CHECK (version >= 1),
  created_at        timestamptz NOT NULL DEFAULT now(),
  created_by        uuid NOT NULL,
  updated_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A removed assignment has when and by whom.
  CONSTRAINT expense_employee_removed_check CHECK ((removed_at IS NULL) = (removed_by IS NULL))
);
CREATE TRIGGER expense_employee_touch BEFORE UPDATE ON payables.expense_employee FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- One employee per person and company, and one person per employee and
-- company, while in force, whether a second comes after the first or
-- races it; submitting reads the caller's over the first.
CREATE UNIQUE INDEX expense_employee_one_per_person ON payables.expense_employee (tenant_id, legal_entity_id, principal_id)
  WHERE removed_at IS NULL;
CREATE UNIQUE INDEX expense_employee_one_per_employee ON payables.expense_employee (tenant_id, legal_entity_id, employee_id)
  WHERE removed_at IS NULL;
-- The list: the tenant's assignments, the latest first, in the order its pages are read.
CREATE INDEX expense_employee_by_created_at ON payables.expense_employee (tenant_id, created_at, id);
SELECT platform.secure_table('payables.expense_employee'::regclass);

-- An assignment is removed once; a removed one is not changed. Its
-- company, person and employee stay (the grant names the columns a
-- removal sets), and none is deleted.
CREATE FUNCTION payables.check_expense_employee_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.removed_at IS NOT NULL THEN
    RAISE EXCEPTION 'expense employee %: a removed assignment is not changed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_employee_removed_once';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION payables.check_expense_employee_change() OWNER TO erp_owner;
CREATE TRIGGER expense_employee_removed_once BEFORE UPDATE ON payables.expense_employee
  FOR EACH ROW EXECUTE FUNCTION payables.check_expense_employee_change();
REVOKE UPDATE ON payables.expense_employee FROM erp_app;
GRANT UPDATE (removed_at, removed_by, version, updated_by) ON payables.expense_employee TO erp_app;

-- A report the employee submitted is marked so for good: it is created
-- `submitted`, an accountant's `entered`, and either is posted once.
ALTER TABLE payables.expense_report
  ADD COLUMN submitted_by_employee boolean NOT NULL DEFAULT false,
  DROP CONSTRAINT expense_report_status_check,
  ADD CONSTRAINT expense_report_status_check CHECK (status IN ('entered', 'submitted', 'posted')) NOT VALID,
  -- An entered report is an accountant's, a submitted one the employee's.
  ADD CONSTRAINT expense_report_submitted_check CHECK (CASE status WHEN 'entered' THEN NOT submitted_by_employee
    WHEN 'submitted' THEN submitted_by_employee ELSE true END) NOT VALID;

-- 000329's rule, widened: a report is entered or submitted first, and
-- posting, once, is its only change.
CREATE OR REPLACE FUNCTION payables.check_expense_report_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status NOT IN ('entered', 'submitted') THEN
      RAISE EXCEPTION 'an expense report is entered or submitted first, not %', NEW.status
        USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
    END IF;
    RETURN NEW;
  END IF;
  -- Whose report it is never changes, for the tables' owner too: the
  -- application may not update the column at all.
  IF OLD.status NOT IN ('entered', 'submitted') OR NEW.status <> 'posted'
     OR NEW.submitted_by_employee IS DISTINCT FROM OLD.submitted_by_employee THEN
    RAISE EXCEPTION 'expense report %: only an entered or submitted report changes, only by being posted, and stays whose it was', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'expense_report_posted_once';
  END IF;
  RETURN NEW;
END $$;

-- Submitting one's own expense reports and reading them, and naming the
-- person who is a company's employee (ADR-0074 As built V111a); neither
-- is an approval permission. The assignments are read with
-- payables.expense.read.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('payables.expense.submit', 'Submit one''s own expense reports as an employee and read them', false),
  ('payables.expense.employee.assign', 'Name the person who is an employee for expense reports, and remove the assignment', false);
