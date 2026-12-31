-- Reverts 000712: the list and its permission, with the grants and
-- segregation-of-duties rules that name it. Partners' tax numbers keep
-- their schemes, which are free text to the previous version.
DROP FUNCTION partner.seed_tax_number_schemes(uuid, uuid);
DROP TABLE partner.tax_number_scheme;
DELETE FROM identity.sod_rule WHERE permission_a = 'partner.tax_scheme.manage' OR permission_b = 'partner.tax_scheme.manage';
DELETE FROM identity.role_permission WHERE permission_code = 'partner.tax_scheme.manage';
DELETE FROM ref.permission WHERE code = 'partner.tax_scheme.manage';
