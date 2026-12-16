-- Binding a person to the tenant's identity provider from the tenant's
-- API (ADR-0031 As built (idpbind); product owner, 2026-12-15): POST
-- /v1/principals/{id}:bind and …:unbind need identity.principal.bind, a
-- permission of its own, not identity.access.manage: whoever binds a
-- person decides who signs in as them. No approval permission (an agent
-- may never hold it either way: both operations are x-agent: false).
--
-- Expand only (06 §6.4). The permission is granted to no role here: a
-- tenant provisioned from now on has it through its first
-- administrator's role, which holds every permission
-- (identity.GrantEveryPermission); an existing tenant's administrators
-- grant it deliberately. Nobody gains access the day this ships.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('identity.principal.bind', 'Bind people to the tenant''s identity providers and remove their binding', false);

-- Removing a person's binding (unbindPrincipal) clears their subject and
-- issuer, so no token signs in as them until they are bound again: a
-- person or service may now be without a subject, which 000002's check
-- refused. A subject still needs its issuer (principal_issuer_with_subject,
-- 000046), and the API still refuses a new person or service without one
-- (identity.subject_required). The previous release never writes such a
-- row, and reads none it cannot show (the subject is optional in its
-- contract). The ALTER holds the table's lock briefly; the table is small.
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.principal DROP CONSTRAINT principal_check;
