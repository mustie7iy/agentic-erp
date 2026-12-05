-- The segregation-of-duties rules on the price permissions carried over to
-- the customer sales data (A006, product owner 2026-12-04; ADR-0067 As
-- built). Migration 000394 moved the customer sales data operations from
-- sales.price.read and .write to sales.customer_sales_data.read and .write
-- and copied the grants, but not the rules: a rule is checked on the
-- operation's permission (authz), so a person a rule on sales.price.write
-- barred from setting up customers' price groups could do it from the day
-- 000394 shipped. As 000555 did for grc.control.sign_off, each rule naming
-- sales.price.read (or .write) in force today or from a later day is
-- copied with sales.customer_sales_data.read (or .write) in that
-- permission's place beside the rule's other permission, so whoever it
-- barred from the customer sales data before 000394 is barred again
-- (unless the tenant has its own rule on the copy's pair, below). A
-- rule naming both price permissions is copied once for each, the other
-- kept. A rule whose other permission is a customer sales data one is not
-- copied: it was made after 000394, under the split, and already says what
-- its tenant wants of the new permissions (a copy would pair a permission
-- with itself, or bar people it never barred). A rule a tenant made after
-- 000394 on a price permission alone is copied as the rest, as 000555
-- copies every rule whatever its day; a copy a tenant later deleted on
-- purpose cannot be told from one never made, and is copied again.
--
-- A rule keeps its pair in one order (permission_a < permission_b); a rule
-- ended today or before is not copied, and a copy is in force for the
-- rule's days from today at the earliest, with its description and in its
-- maker's name. Unlike 000555, whose permission was new so no rule could
-- name it, a tenant may already have the copy's pair (ADR-0067 As built
-- advised one, createSodRule): a copy overlapping a rule on its pair is not
-- added (ON CONFLICT DO NOTHING; the exclusion constraint), so a tenant's
-- own rule stands as it made it, also when it covers fewer of the days
-- (after it ends, the copy's pair is unbarred; a question listed for the
-- product owner), and running this twice adds nothing. A
-- copy's id is derived from its rule's id and its permission (md5, as
-- 000054 and 000163 derive ids) instead of 000555's gen_random_uuid, so
-- the down removes the copies and nothing a tenant made. No audit record
-- or event, as 000555's copies: they repeat rules already audited, and the
-- migration runs outside any request. Nobody loses a grant: a person
-- holding both permissions of a copy is barred from both by authz, and
-- shown so (Effective), as under any rule made while grants were in place.
--
-- The rules are read under a SHARE lock, so one made meanwhile waits and
-- is not missed (a lock not had within the timeout fails the migration,
-- which the next start retries), and with row-level security off, so
-- every tenant's are copied or, run by a role that does not bypass it, the
-- migration fails instead of copying none.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
LOCK TABLE identity.sod_rule IN SHARE MODE;

INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, valid_to, created_by)
SELECT r.tenant_id, md5(r.id::text || '/' || m.target)::uuid, least(side.other, m.target), greatest(side.other, m.target), r.description,
  greatest(r.valid_from, current_date), r.valid_to, r.created_by
FROM identity.sod_rule r
CROSS JOIN LATERAL (VALUES (r.permission_a, r.permission_b), (r.permission_b, r.permission_a)) AS side(source, other)
JOIN (VALUES ('sales.price.read', 'sales.customer_sales_data.read'), ('sales.price.write', 'sales.customer_sales_data.write')) AS m(source, target)
  ON m.source = side.source
WHERE side.other NOT IN ('sales.customer_sales_data.read', 'sales.customer_sales_data.write')
  AND (r.valid_to IS NULL OR r.valid_to > current_date)
ON CONFLICT DO NOTHING;
