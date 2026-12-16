-- A tenant's name is unique among the cell's live tenants (product owner
-- 2026-12-15; ADR-0015 As built, tenant names; 03-data-model §3.3): an
-- operator who retries createTenant under a new Idempotency-Key no longer
-- creates a second tenant of the same name (ADR-0008 As built, canon2).
--
-- Live is every status but offboarded: provisioning, active and
-- suspended. A suspended tenant is still the customer's and comes back by
-- resume, so it keeps its name and resume never meets a clash; an
-- offboarded tenant is final (ADR-0015), so its name is free again, and
-- an erased tenant brought back by an import (ADR-0029) is refused when a
-- live tenant took the name meanwhile.
--
-- Names are compared by tenancy.tenant_name_key: lower case by Unicode's
-- simple case mapping, every run of white space one space, none at either
-- end. The case mapping and the white space class are PostgreSQL's own
-- built-in C.UTF-8 collation's (pg_c_utf8, PostgreSQL 17), not the
-- operating system's locale, so the key is the same on every server of a
-- major version. The stored name is unchanged.
--
-- Expand only (06 §6.4): the previous version reads and writes the
-- tenant as before; its second provisioning of a live name is refused,
-- which is the rule. Live tenants already sharing a key refuse the
-- migration, naming them, for an operator to offboard one: nothing is
-- renamed.
CREATE FUNCTION tenancy.tenant_name_key(name text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN pg_catalog.btrim(pg_catalog.regexp_replace(pg_catalog.lower(name COLLATE pg_catalog.pg_c_utf8), '[[:space:]]+', ' ', 'g'), ' ');

-- The tenants are locked from the guard to the index (SHARE, as 000042
-- and its followers lock what they read): a live tenant written
-- in between would otherwise reach the index as a bare unique violation
-- instead of the guard's message naming the clash.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off; -- the guard reads every tenant's row: a role held to row-level security fails here, not on zero rows (06 §6.4)
LOCK TABLE tenancy.tenant IN SHARE MODE;
DO $$
DECLARE
  clashes text;
BEGIN
  SELECT string_agg(format('%L: %s', key, ids), '; ' ORDER BY key) INTO clashes
    FROM (SELECT tenancy.tenant_name_key(name) AS key, string_agg(format('%s (%s, %L)', id, status, name), ', ' ORDER BY id) AS ids
            FROM tenancy.tenant
           WHERE status <> 'offboarded'
           GROUP BY 1
          HAVING count(*) > 1) d;
  IF clashes IS NOT NULL THEN
    RAISE EXCEPTION 'live tenants share a name, which 000585 makes unique; offboard all but one of each: %', clashes
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'tenant_name_live';
  END IF;
END $$;
RESET row_security;

CREATE UNIQUE INDEX tenant_name_live ON tenancy.tenant (tenancy.tenant_name_key(name)) WHERE status <> 'offboarded';
