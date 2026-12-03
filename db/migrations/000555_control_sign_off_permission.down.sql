-- Back to grc.control.write on the sign-offs: the previous release reads
-- that, so dropping the new permission, its grants and any
-- segregation-of-duties rule naming it takes no one's access away that
-- the write does not give (a role given the new permission alone loses
-- signing until it is given the write). Row-level security is off so
-- every tenant's rows go (or the migration fails).
SET LOCAL row_security = off;
DELETE FROM identity.sod_rule WHERE permission_a = 'grc.control.sign_off' OR permission_b = 'grc.control.sign_off';
DELETE FROM identity.role_permission WHERE permission_code = 'grc.control.sign_off';
DELETE FROM ref.permission WHERE code = 'grc.control.sign_off';
