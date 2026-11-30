-- Audit files generated, which the previous version cannot hold (or
-- serve), are refused (06 §6.4: a down migration loses no data); otherwise
-- the down drops what 000532 added: the table, its permissions, their
-- grants and any segregation-of-duties rule naming them.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM tax.audit_file) THEN
    RAISE EXCEPTION 'tax audit files exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a IN ('tax.audit_file.generate', 'tax.audit_file.read')
  OR permission_b IN ('tax.audit_file.generate', 'tax.audit_file.read');
DELETE FROM identity.role_permission WHERE permission_code IN ('tax.audit_file.generate', 'tax.audit_file.read');
DELETE FROM ref.permission WHERE code IN ('tax.audit_file.generate', 'tax.audit_file.read');
DROP TABLE tax.audit_file;
REVOKE USAGE ON SCHEMA tax FROM erp_worker;
DROP FUNCTION tax.check_audit_file_change();
