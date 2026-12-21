-- A customer's contact persons (V231; ADR-0063 As built V231; 03-data-model
-- §3.6): the people at a customer that sales and collections speak to, by
-- name, with their function, department, e-mail address and telephone
-- number when known (SAP's KNVK, from memory). Changed in place by their
-- own requests, never deleted: a person who leaves is set inactive.
--
-- The row needs the customer role (the foreign key to partner_role through
-- role_customer, as customer_company has it). A contact person's name and
-- details are personal data (ADR-0079 §9): the inventory lists them, the
-- partner's reads mask them while its personal data is blocked, and a
-- deletion run blanks them with the partner's. Once the partner's personal
-- data is deleted, no contact person is added to it and its rows change
-- only to their blanked form (contact_person_personal_data_deleted).
--
-- Expand only (06 §6.4): a new table the release before neither writes nor
-- reads.
CREATE TABLE partner.contact_person (
  tenant_id      uuid NOT NULL,
  id             uuid NOT NULL,
  partner_id     uuid NOT NULL,
  role_customer  text NOT NULL DEFAULT 'customer' CONSTRAINT contact_person_role_customer_check CHECK (role_customer = 'customer'),
  name           text NOT NULL CONSTRAINT contact_person_name_check CHECK (char_length(name) BETWEEN 1 AND 200),
  function       text CONSTRAINT contact_person_function_check CHECK (char_length(function) BETWEEN 1 AND 100),
  department     text CONSTRAINT contact_person_department_check CHECK (char_length(department) BETWEEN 1 AND 100),
  email          text CONSTRAINT contact_person_email_check CHECK (char_length(email) BETWEEN 1 AND 320),
  phone          text CONSTRAINT contact_person_phone_check CHECK (char_length(phone) BETWEEN 1 AND 40),
  status         text NOT NULL DEFAULT 'active' CONSTRAINT contact_person_status_check CHECK (status IN ('active', 'inactive')),
  version        integer NOT NULL DEFAULT 1 CONSTRAINT contact_person_version_check CHECK (version >= 1),
  created_at     timestamptz NOT NULL DEFAULT now(),
  created_by     uuid NOT NULL,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT contact_person_customer FOREIGN KEY (tenant_id, partner_id, role_customer) REFERENCES partner.partner_role (tenant_id, partner_id, role)
);
-- The list: a customer's contact persons in the order they were added,
-- the order its pages are read in.
CREATE INDEX contact_person_by_partner ON partner.contact_person (tenant_id, partner_id, created_at, id);
CREATE TRIGGER contact_person_touch BEFORE UPDATE ON partner.contact_person FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('partner.contact_person'::regclass);
-- The customer and the role stay; only the person's details, the status
-- and the row's version change.
REVOKE UPDATE ON partner.contact_person FROM erp_app;
GRANT UPDATE (name, function, department, email, phone, status, version, updated_by) ON partner.contact_person TO erp_app;

-- Once a deletion run blanked the partner's personal data (ADR-0079 §12),
-- a contact person is neither added to it nor changed but to its blanked
-- form: each personal column the marker, an empty one empty, the status
-- as it was.
CREATE FUNCTION partner.check_contact_person() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  deleted boolean;
BEGIN
  SELECT p.personal_data_deleted_at IS NOT NULL INTO deleted FROM partner.business_partner p WHERE p.tenant_id = NEW.tenant_id AND p.id = NEW.partner_id;
  IF NOT coalesce(deleted, false) THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'INSERT' OR NOT (NEW.name = '[deleted]' AND NEW.status = OLD.status
      AND NEW.function IS NOT DISTINCT FROM CASE WHEN OLD.function IS NOT NULL THEN '[deleted]' END
      AND NEW.department IS NOT DISTINCT FROM CASE WHEN OLD.department IS NOT NULL THEN '[deleted]' END
      AND NEW.email IS NOT DISTINCT FROM CASE WHEN OLD.email IS NOT NULL THEN '[deleted]' END
      AND NEW.phone IS NOT DISTINCT FROM CASE WHEN OLD.phone IS NOT NULL THEN '[deleted]' END) THEN
    RAISE EXCEPTION 'contact person of business partner %: its personal data is deleted; the contact person is only blanked (contact_person_personal_data_deleted)',
      NEW.partner_id USING ERRCODE = 'check_violation', CONSTRAINT = 'contact_person_personal_data_deleted';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION partner.check_contact_person() OWNER TO erp_owner;
CREATE TRIGGER contact_person_personal_data_deleted BEFORE INSERT OR UPDATE ON partner.contact_person
  FOR EACH ROW EXECUTE FUNCTION partner.check_contact_person();
