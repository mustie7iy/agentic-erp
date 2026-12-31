-- The tax number schemes a partner's tax number is given under, as a
-- tenant's own reference data (ADR-0088; 03-data-model §3.6; product owner
-- 2026-12-30: "Keep the list as admin-editable reference data, not
-- hardcoded"). The content is the product owner's own and unsigned: no
-- tax adviser has confirmed it.
--
-- Expand only (06 §6.4): the previous version neither reads nor writes
-- the table, and its catalog has one permission more than it checks.
CREATE TABLE partner.tax_number_scheme (
  tenant_id     uuid NOT NULL,
  id            uuid NOT NULL,
  code          text NOT NULL CONSTRAINT tax_number_scheme_code_check CHECK (code ~ '^[A-Z]{2}_[A-Z0-9_]+$' AND length(code) <= 40),
  country_code  char(2) NOT NULL REFERENCES ref.country,
  region        text CONSTRAINT tax_number_scheme_region_check CHECK (region ~ '^[A-Z0-9]{1,3}$'),
  name          text NOT NULL CONSTRAINT tax_number_scheme_name_check CHECK (length(name) <= 100 AND length(trim(name)) > 0),
  is_default    boolean NOT NULL DEFAULT false,
  -- An RE2 regular expression the application checks the whole of a
  -- normalised number against; none: only an empty number is refused.
  pattern       text CONSTRAINT tax_number_scheme_pattern_check CHECK (length(pattern) BETWEEN 1 AND 200),
  -- What a number that does not match the pattern is: refused, or recorded
  -- with a warning.
  on_mismatch   text NOT NULL DEFAULT 'error' CONSTRAINT tax_number_scheme_on_mismatch_check CHECK (on_mismatch IN ('error', 'warning')),
  is_active     boolean NOT NULL DEFAULT true,
  version       integer NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  created_by    uuid NOT NULL,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid NOT NULL,
  CONSTRAINT tax_number_scheme_code_once PRIMARY KEY (tenant_id, code),
  CONSTRAINT tax_number_scheme_id_once UNIQUE (tenant_id, id),
  -- A supplier invoice asks whether a supplier holds a number of the
  -- company's country by the scheme's first letters (ADR-0049 §6).
  CONSTRAINT tax_number_scheme_country_check CHECK (left(code, 3) = country_code || '_')
);
-- A country has at most one scheme a form offers first.
CREATE UNIQUE INDEX tax_number_scheme_one_default ON partner.tax_number_scheme (tenant_id, country_code) WHERE is_default AND is_active;
CREATE TRIGGER tax_number_scheme_touch BEFORE UPDATE ON partner.tax_number_scheme FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('partner.tax_number_scheme'::regclass);

-- A scheme's code and country stay as created: partners' numbers name the
-- code. It is deactivated, never deleted (no DELETE grant, 000011).
REVOKE UPDATE ON partner.tax_number_scheme FROM erp_app;
GRANT UPDATE (region, name, is_default, pattern, on_mismatch, is_active, version, updated_at, updated_by) ON partner.tax_number_scheme TO erp_app;

-- The ten schemes the product owner gave on 2026-12-30, for one tenant:
-- called here for every tenant that exists and by the provisioning of a
-- new one. AE_EXCISE_TRN came without a pattern. A pattern mismatch is a
-- warning for CA_QST, CA_PST_SK and CA_RST_MB and an error for the others.
-- Security invoker: it writes what its caller may.
CREATE FUNCTION partner.seed_tax_number_schemes(tenant uuid, actor uuid) RETURNS void
LANGUAGE sql SET search_path = pg_catalog, pg_temp AS $$
  INSERT INTO partner.tax_number_scheme (tenant_id, id, code, country_code, region, name, is_default, pattern, on_mismatch, created_by, updated_by)
  SELECT tenant, gen_random_uuid(), s.code, s.country, s.region, s.name, s.is_default, s.pattern, s.on_mismatch, actor, actor
  FROM (VALUES
    ('AE_VAT_TRN', 'AE', NULL, 'VAT TRN', true, '^\d{15}$', 'error'),
    ('AE_TIN', 'AE', NULL, 'TIN (e-invoicing)', false, '^\d{10}$', 'error'),
    ('AE_CT_TRN', 'AE', NULL, 'Corporate Tax TRN', false, '^\d{15}$', 'error'),
    ('AE_EXCISE_TRN', 'AE', NULL, 'Excise Tax TRN', false, NULL, 'error'),
    ('CA_GST_HST', 'CA', NULL, 'GST/HST number', true, '^\d{9}RT\d{4}$', 'error'),
    ('CA_QST', 'CA', 'QC', 'QST number', false, '^(\d{10}TQ\d{4}|NR\d{8}|\d{9})$', 'warning'),
    ('CA_PST_BC', 'CA', 'BC', 'PST number (British Columbia)', false, '^PST\d{8}$', 'error'),
    ('CA_PST_SK', 'CA', 'SK', 'PST number (Saskatchewan)', false, '^\d{7}$', 'warning'),
    ('CA_RST_MB', 'CA', 'MB', 'RST number (Manitoba)', false, '^(\d{7}|\d{9}MT\d{4})$', 'warning'),
    ('CA_BN', 'CA', NULL, 'Business Number', false, '^\d{9}$', 'error')
  ) AS s (code, country, region, name, is_default, pattern, on_mismatch)
$$;
ALTER FUNCTION partner.seed_tax_number_schemes(uuid, uuid) OWNER TO erp_owner;
REVOKE EXECUTE ON FUNCTION partner.seed_tax_number_schemes(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION partner.seed_tax_number_schemes(uuid, uuid) TO erp_app;

-- Maintaining the list takes its own permission: no configuration
-- permission fits, since those govern the configuration document, whose
-- changes one person proposes and another approves. It goes to every
-- tenant's administrator role (provisioning's tenant_admin, which holds
-- every permission of the catalog on its first day), from today and
-- without an end, in the name of who made the role; no other role gains
-- it. The roles are read under a SHARE lock and with row-level security
-- off, as 000555 reads the grants it copies.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('partner.tax_scheme.manage', 'Maintain the tax number schemes', false);
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
LOCK TABLE identity.role IN SHARE MODE;
INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
SELECT r.tenant_id, gen_random_uuid(), r.id, 'partner.tax_scheme.manage', current_date, r.created_by
FROM identity.role r WHERE r.code = 'tenant_admin' AND r.status = 'active';

-- Every tenant's list, in the name of who made its administrator role, or
-- its first principal; a tenant with neither (an erased one keeps its row)
-- has no one to keep a list for.
SELECT partner.seed_tax_number_schemes(a.tenant_id, a.actor)
FROM (SELECT t.id AS tenant_id, coalesce(
        (SELECT r.created_by FROM identity.role r WHERE r.tenant_id = t.id AND r.code = 'tenant_admin'),
        (SELECT p.id FROM identity.principal p WHERE p.tenant_id = t.id ORDER BY p.created_at, p.id LIMIT 1)) AS actor
      FROM tenancy.tenant t ORDER BY t.id) a
WHERE a.actor IS NOT NULL;
