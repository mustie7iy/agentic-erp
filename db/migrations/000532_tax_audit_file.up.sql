-- The FTA VAT Audit File (T65g; ADR-0061 §10-§12 and As built T65g;
-- 03-data-model §3.20): a file of one FTA registration (its TRN) and a
-- period, generated as the FTA's "Requirements Document for Tax Accounting
-- Software" (October 2017) Appendix 5 lays it out. A request queues it in
-- the request's transaction with its Operation; the audit file writer
-- (taxfiling.AuditFileWriter) builds the CSV, writes it once to object
-- storage and records it ready with its hash, size and counts, or failed
-- with the problem code that stopped it. Nothing else is stored: the file
-- names suppliers and customers, which the object holds, not this table.
-- registration_id is this schema's; operation_id the platform's and
-- requested_by the identity context's, so neither has a foreign key (02
-- §2.1). Expand only: a new table and two permissions, which the previous
-- version neither reads nor writes (06 §6.4).
CREATE TABLE tax.audit_file (
  tenant_id         uuid NOT NULL,
  id                uuid NOT NULL,
  registration_id   uuid NOT NULL,
  period_from       date NOT NULL,
  period_to         date NOT NULL,
  -- The FAF's version (Appendix 5, FAFVersion's default): the only one.
  format_version    text NOT NULL DEFAULT 'FAFv1.0.0' CONSTRAINT audit_file_format_check CHECK (format_version = 'FAFv1.0.0'),
  status            text NOT NULL DEFAULT 'queued' CONSTRAINT audit_file_status_check CHECK (status IN ('queued', 'ready', 'failed')),
  operation_id      uuid NOT NULL,     -- platform.operation: the generation's Operation
  object_key        text,              -- tenants/<tenant>/tax-audit-files/<id>.csv
  sha256            bytea,
  size_bytes        bigint,
  purchase_lines    integer,           -- the supplier table's rows
  supply_lines      integer,           -- the customer table's rows
  ledger_lines      integer,           -- the general ledger table's rows
  failure_code      text,              -- the problem code that failed it
  ready_at          timestamptz,
  requested_by      uuid NOT NULL,     -- identity context: the person who asked for it
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  version           integer NOT NULL DEFAULT 1 CONSTRAINT audit_file_version_check CHECK (version >= 1),
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, registration_id) REFERENCES tax.registration (tenant_id, id),
  -- One day to 371 days, as the request checks it.
  CONSTRAINT audit_file_period_check CHECK (period_from <= period_to AND period_to - period_from <= 370),
  -- A ready file names its object, hash, size and counts, and when it was
  -- ready; a file that is not, none of them.
  CONSTRAINT audit_file_ready_check CHECK ((status = 'ready') = (ready_at IS NOT NULL)
    AND (ready_at IS NULL) = (object_key IS NULL) AND (ready_at IS NULL) = (sha256 IS NULL) AND (ready_at IS NULL) = (size_bytes IS NULL)
    AND (ready_at IS NULL) = (purchase_lines IS NULL) AND (ready_at IS NULL) = (supply_lines IS NULL) AND (ready_at IS NULL) = (ledger_lines IS NULL)),
  CONSTRAINT audit_file_figures_check CHECK ((sha256 IS NULL OR octet_length(sha256) = 32) AND (size_bytes IS NULL OR size_bytes > 0)
    AND (purchase_lines IS NULL OR purchase_lines >= 0) AND (supply_lines IS NULL OR supply_lines >= 0) AND (ledger_lines IS NULL OR ledger_lines >= 0)),
  -- A failed file says why; another does not.
  CONSTRAINT audit_file_failed_check CHECK ((status = 'failed') = (failure_code IS NOT NULL))
);
CREATE TRIGGER audit_file_touch BEFORE UPDATE ON tax.audit_file FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- The list reads a registration's files newest first; the writer claims a
-- tenant's queued files in order.
CREATE INDEX audit_file_by_registration ON tax.audit_file (tenant_id, registration_id, created_at DESC, id DESC);
CREATE INDEX audit_file_queued ON tax.audit_file (tenant_id, created_at, id) WHERE status = 'queued';
SELECT platform.secure_table('tax.audit_file'::regclass);

-- A ready or failed file is fixed (write-once): either is its last change.
CREATE FUNCTION tax.check_audit_file_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status <> 'queued' THEN
    RAISE EXCEPTION 'tax audit file %: a % file is not changed (audit_file_settled_fixed)', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'audit_file_settled_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION tax.check_audit_file_change() OWNER TO erp_owner;
CREATE TRIGGER audit_file_settled_fixed BEFORE UPDATE ON tax.audit_file FOR EACH ROW EXECUTE FUNCTION tax.check_audit_file_change();
-- The writer settles a file; what it covers and who asked stay, and no
-- file is deleted.
REVOKE UPDATE, DELETE ON tax.audit_file FROM erp_app;
GRANT UPDATE (status, object_key, sha256, size_bytes, purchase_lines, supply_lines, ledger_lines, failure_code, ready_at, version)
  ON tax.audit_file TO erp_app;
-- The writer finds, as the worker role across tenants, the tenants with
-- queued files.
GRANT USAGE ON SCHEMA tax TO erp_worker;
GRANT SELECT (tenant_id, status) ON tax.audit_file TO erp_worker;

-- Generating and reading audit files (ADR-0061 §11): people only, as the
-- operations' x-agent says. Expand (06 §6.4), as 000394 copies grants: a
-- role that prepares tax returns generates audit files and one that reads
-- them reads audit files, each grant in force today or later copied for
-- its days, from today at the earliest, naming who made the grant it
-- copies. Read under a SHARE lock with row-level security off, so every
-- tenant's grants are copied and none made meanwhile is missed.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('tax.audit_file.generate', 'Generate the FTA VAT Audit File of a tax registration and a period', false),
  ('tax.audit_file.read', 'List, read and download the FTA VAT Audit Files of the registrations one sees', false);

SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
LOCK TABLE identity.role_permission IN SHARE MODE;

INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, valid_to, created_by)
SELECT rp.tenant_id, gen_random_uuid(), rp.role_id,
  CASE rp.permission_code WHEN 'tax.return.prepare' THEN 'tax.audit_file.generate' ELSE 'tax.audit_file.read' END,
  greatest(rp.valid_from, current_date), rp.valid_to, rp.created_by
FROM identity.role_permission rp
WHERE rp.permission_code IN ('tax.return.prepare', 'tax.return.read')
  AND (rp.valid_to IS NULL OR rp.valid_to > current_date);
