-- The previous release knows a run queued or cancelled alone. A run
-- claimed, running or ended by its runner would break the rules the down
-- restores and lose who claimed it, its session and why it ended; the
-- down refuses rather than losing them (06 §6.4: a down migration loses
-- no data). Row-level security is off so every tenant's rows are read.
SET LOCAL row_security = off;
DO $$
BEGIN
  IF EXISTS (SELECT FROM agents.run WHERE status NOT IN ('queued', 'cancelled')) THEN
    RAISE EXCEPTION 'agent runs were claimed; 000588 cannot be reverted without losing them (agent_run_claims_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_run_claims_kept';
  END IF;
END $$;

REVOKE UPDATE ON agents.run FROM erp_app;
GRANT UPDATE (status, cancelled_by, cancelled_at, version, updated_by) ON agents.run TO erp_app;

CREATE OR REPLACE FUNCTION agents.check_run_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'cancelled' THEN
    RAISE EXCEPTION 'agent run %: it is cancelled, so it changes no more (agent_run_ended_fixed)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_run_ended_fixed';
  END IF;
  RETURN NEW;
END $$;

DROP INDEX agents.agent_run_of_session;
DROP INDEX agents.agent_run_one_at_a_time;
CREATE UNIQUE INDEX agent_run_one_at_a_time ON agents.run (tenant_id, agent) WHERE status = 'queued';

ALTER TABLE agents.run
  DROP CONSTRAINT agent_run_reason_given_check,
  DROP CONSTRAINT agent_run_ended_check,
  DROP CONSTRAINT agent_run_session_check,
  DROP CONSTRAINT agent_run_claimed_check,
  DROP CONSTRAINT agent_run_status_check,
  DROP CONSTRAINT agent_run_session_fk,
  DROP COLUMN reason,
  DROP COLUMN reason_code,
  DROP COLUMN ended_at,
  DROP COLUMN session_id,
  DROP COLUMN claimed_at,
  DROP COLUMN claimed_by;
ALTER TABLE agents.run ADD CONSTRAINT agent_run_status_check CHECK (status IN ('queued', 'cancelled'));
