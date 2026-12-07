-- Removes the copies the up made and nothing else: a copy's id is derived
-- from its rule's id and its customer sales data permission, so a rule a
-- tenant made on these permissions itself (a random id) stays, unlike
-- 000555's down, which drops its permission and so every rule naming it.
-- The previous release checks the customer sales data permissions as this
-- one does, so the rules left bar under it what they bar now; only the
-- copies' bars go, as before the up. A control linked to a copy then
-- reads it as not found, as after 000555's down. Row-level security is off
-- so every tenant's copies go (or the migration fails).
SET LOCAL row_security = off;
DELETE FROM identity.sod_rule c
USING identity.sod_rule r, (VALUES ('sales.customer_sales_data.read'), ('sales.customer_sales_data.write')) AS t(target)
WHERE c.tenant_id = r.tenant_id AND c.id = md5(r.id::text || '/' || t.target)::uuid
  AND t.target IN (c.permission_a, c.permission_b);
