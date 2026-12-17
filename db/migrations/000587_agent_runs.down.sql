-- A run, queued or cancelled, would be dropped with its table, and with
-- it who asked for what; the down refuses rather than losing it (06 §6.4:
-- a down migration loses no data). Then the permission, its grants and
-- any segregation-of-duties rule naming it go, which takes no access away
-- that the previous release gives. Row-level security is off so every
-- tenant's rows are read and go (or the migration fails).
SET LOCAL row_security = off;
DO $$
BEGIN
  IF EXISTS (SELECT FROM agents.run) THEN
    RAISE EXCEPTION 'agent runs exist; 000587 cannot be reverted without losing them (agent_runs_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_runs_kept';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'agents.run.request' OR permission_b = 'agents.run.request';
DELETE FROM identity.role_permission WHERE permission_code = 'agents.run.request';
DELETE FROM ref.permission WHERE code = 'agents.run.request';
DROP TABLE agents.run;
DROP FUNCTION agents.check_run_change();
