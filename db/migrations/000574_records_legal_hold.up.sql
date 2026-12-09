-- Legal holds (V494; ADR-0079 §13; 03-data-model §3.32): a records
-- administrator places a hold, with a reason, on a business partner or on
-- a company's fiscal year while an audit, a dispute or litigation needs
-- what it covers kept as it is; while it is active, a deletion run skips
-- the partner (skip reason legal_hold) and an archiving run of the year is
-- refused or fails. Releasing it is a change of its own; neither placing
-- nor releasing deletes or changes anything else. partner_id is the
-- partner context's, legal_entity_id the tenancy context's, placed_by and
-- released_by the identity context's: no foreign key leaves the schema
-- (02 §2.1). Expand only (06 §6.4): a new table, a check widened by one
-- value the previous version never writes, and one permission.

-- A hold covers one partner (scope business_partner) or one fiscal year
-- of one company (scope fiscal_year), never both. partner_number is the
-- partner's when the hold was placed. It is active until released, once.
CREATE TABLE records.legal_hold (
  tenant_id        uuid NOT NULL,
  id               uuid NOT NULL,
  scope            text NOT NULL CONSTRAINT legal_hold_scope_check CHECK (scope IN ('business_partner', 'fiscal_year')),
  partner_id       uuid,              -- partner context
  partner_number   text CONSTRAINT legal_hold_partner_number_check CHECK (length(partner_number) BETWEEN 1 AND 40),
  legal_entity_id  uuid,              -- tenancy context
  fiscal_year      smallint CONSTRAINT legal_hold_fiscal_year_check CHECK (fiscal_year BETWEEN 1900 AND 9999),
  reason           text NOT NULL CONSTRAINT legal_hold_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 2000),
  released_at      timestamptz,
  released_by      uuid,              -- identity context
  release_reason   text CONSTRAINT legal_hold_release_reason_check CHECK (btrim(release_reason) <> '' AND length(release_reason) <= 2000),
  version          integer NOT NULL DEFAULT 1 CONSTRAINT legal_hold_version_check CHECK (version >= 1),
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,     -- identity context: who placed it
  updated_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A partner's hold names the partner alone; a fiscal year's the company and the year alone.
  CONSTRAINT legal_hold_target_check CHECK (CASE scope
    WHEN 'business_partner' THEN partner_id IS NOT NULL AND partner_number IS NOT NULL AND legal_entity_id IS NULL AND fiscal_year IS NULL
    ELSE partner_id IS NULL AND partner_number IS NULL AND legal_entity_id IS NOT NULL AND fiscal_year IS NOT NULL END),
  -- A released hold has when, by whom and why.
  CONSTRAINT legal_hold_released_check CHECK ((released_at IS NULL) = (released_by IS NULL) AND (released_at IS NULL) = (release_reason IS NULL))
);
CREATE TRIGGER legal_hold_touch BEFORE UPDATE ON records.legal_hold FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- What the deleter and the archiver ask: is the partner, or the company's
-- year, under an active hold.
CREATE INDEX legal_hold_partner_active ON records.legal_hold (tenant_id, partner_id) WHERE released_at IS NULL AND scope = 'business_partner';
CREATE INDEX legal_hold_year_active ON records.legal_hold (tenant_id, legal_entity_id, fiscal_year) WHERE released_at IS NULL AND scope = 'fiscal_year';
-- The list: the tenant's holds, the latest first, in the order its pages are read.
CREATE INDEX legal_hold_by_created_at ON records.legal_hold (tenant_id, created_at, id);
SELECT platform.secure_table('records.legal_hold'::regclass);

-- A hold is released once; a released hold is not changed, by the owner
-- either. What it covers, its reason and who placed it stay (the grant
-- names the columns a release sets), and no hold is deleted.
CREATE FUNCTION records.check_legal_hold_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.released_at IS NOT NULL THEN
    RAISE EXCEPTION 'legal hold %: a released hold is not changed (legal_hold_released_once)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'legal_hold_released_once';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION records.check_legal_hold_change() OWNER TO erp_owner;
CREATE TRIGGER legal_hold_released_once BEFORE UPDATE ON records.legal_hold
  FOR EACH ROW EXECUTE FUNCTION records.check_legal_hold_change();
REVOKE UPDATE ON records.legal_hold FROM erp_app;
GRANT UPDATE (released_at, released_by, release_reason, version, updated_by) ON records.legal_hold TO erp_app;

-- A deletion run skips a subject under a legal hold (legal_hold), besides
-- the partner context's reasons.
ALTER TABLE records.deletion_run_subject DROP CONSTRAINT deletion_run_subject_skip_reason_check,
  ADD CONSTRAINT deletion_run_subject_skip_reason_check CHECK (skip_reason IN ('already_deleted', 'block_lifted', 'blocked_again', 'open_item', 'legal_hold'));

-- Placing and releasing legal holds (ADR-0079 §13); they are read with
-- records.retention.read.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('records.legal_hold.manage', 'Place and release legal holds that stop the deletion and archiving of what they cover', false);
