-- The previous release has no binding through the tenant's API. A person
-- or service whose binding was removed has no subject, which the check
-- the down restores refuses; rather than invent a subject for them (who
-- would sign in as it?), the down refuses while one exists
-- (principals_unbound_kept): bind them first (06 §6.4: a down migration
-- loses no data). Then the permission, its grants and any
-- segregation-of-duties rule naming it go, which takes no access away that
-- the previous release gives. Row-level security is off so every tenant's
-- rows are read and go (or the migration fails).
SET LOCAL row_security = off;
SET LOCAL lock_timeout = '5s';
LOCK TABLE identity.principal IN SHARE MODE;
DO $$
BEGIN
  IF EXISTS (SELECT FROM identity.principal WHERE kind <> 'agent' AND external_subject IS NULL) THEN
    RAISE EXCEPTION 'people or services whose binding was removed exist; 000586 cannot be reverted until they are bound again (principals_unbound_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'principals_unbound_kept';
  END IF;
END $$;
ALTER TABLE identity.principal ADD CONSTRAINT principal_check CHECK (kind = 'agent' OR external_subject IS NOT NULL);
DELETE FROM identity.sod_rule WHERE permission_a = 'identity.principal.bind' OR permission_b = 'identity.principal.bind';
DELETE FROM identity.role_permission WHERE permission_code = 'identity.principal.bind';
DELETE FROM ref.permission WHERE code = 'identity.principal.bind';
