-- Reverts 000691: the two lookup permissions leave the catalog with the
-- grants and segregation-of-duties rules that name them (the previous
-- version knows neither, and a catalog row is referenced by both).
DELETE FROM identity.sod_rule WHERE permission_a IN ('lookup.code.read', 'lookup.party.read') OR permission_b IN ('lookup.code.read', 'lookup.party.read');
DELETE FROM identity.role_permission WHERE permission_code IN ('lookup.code.read', 'lookup.party.read');
DELETE FROM ref.permission WHERE code IN ('lookup.code.read', 'lookup.party.read');
