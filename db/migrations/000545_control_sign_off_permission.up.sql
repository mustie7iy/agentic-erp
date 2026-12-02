-- Signing a control off under its own permission (T98e; ADR-0078 §14 and
-- As built; product owner, 2026-12-01): POST /v1/controls/{id}/sign-offs
-- and …/sign-offs/{sign_off_id}:withdraw need grc.control.sign_off, in
-- place of grc.control.write, so an owner signs without being able to
-- record, change or retire any control, and the library's write alone no
-- longer signs. Only the control's owner signs, as before: the permission
-- is necessary, not sufficient.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('grc.control.sign_off', 'Sign off the controls one owns and withdraw their sign-offs', false);

-- Expand (06 §6.4), as 000394 did for the customer sales data: no owner
-- who can sign today loses it the day this ships. What is copied: every
-- role grant of grc.control.write in force today or from a later day, for
-- the same days but from today at the earliest (the database's day, as a
-- grant's default; the permission exists from today). A grant ended today
-- or before is not copied. The copy names whoever made the grant it
-- copies; its id is v4 (gen_random_uuid), not the application's v7, which
-- no reader orders grants by creation with. Agents' roles are copied as
-- any role is: both operations are x-agent: false, so an agent holding
-- the permission is still refused them (403 identity.agent_not_allowed).
--
-- The grants are read under a SHARE lock, so one made meanwhile waits and
-- is not missed (a lock not had within the timeout fails the migration,
-- which the next start retries), and with row-level security off, so
-- every tenant's are copied or, run by a role that does not bypass it, the
-- migration fails instead of copying none.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
LOCK TABLE identity.role_permission IN SHARE MODE;

INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, valid_to, created_by)
SELECT rp.tenant_id, gen_random_uuid(), rp.role_id, 'grc.control.sign_off', greatest(rp.valid_from, current_date), rp.valid_to, rp.created_by
FROM identity.role_permission rp
WHERE rp.permission_code = 'grc.control.write'
  AND (rp.valid_to IS NULL OR rp.valid_to > current_date);
