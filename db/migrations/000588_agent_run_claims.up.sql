-- Agent runs claimed and settled (ADR-0086 S2; product owner, 2026-12-17,
-- design A of the ask-an-agent plan): the agent's runner claims the queued
-- run of its agent, which is then claimed; the session it starts for the
-- run makes it running and is named by it; the session's end settles it
-- completed, failed or refused, or the runner fails a claimed run it
-- could not start. A run refused at its claim (its requester deactivated,
-- a permission or a company's access gone) ends refused with why; while
-- the tenant's AI is off its runner's claim is refused and it waits
-- queued. Expand only (06 §6.4): new columns, wider rules.

-- claimed_by is the agent principal that claimed the run (the identity
-- context's: no foreign key leaves the schema, 02 §2.1); session_id the
-- session started for it, in this schema; reason_code and reason why a
-- run failed or was refused, a problem's code and its detail.
ALTER TABLE agents.run
  ADD COLUMN claimed_by  uuid,
  ADD COLUMN claimed_at  timestamptz,
  ADD COLUMN session_id  uuid,
  ADD COLUMN ended_at    timestamptz,
  ADD COLUMN reason_code text CONSTRAINT agent_run_reason_code_check CHECK (reason_code ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$' AND length(reason_code) <= 100),
  ADD COLUMN reason      text CONSTRAINT agent_run_reason_check CHECK (length(reason) BETWEEN 1 AND 1000),
  ADD CONSTRAINT agent_run_session_fk FOREIGN KEY (tenant_id, session_id) REFERENCES agents.session (tenant_id, id);

ALTER TABLE agents.run DROP CONSTRAINT agent_run_status_check;
ALTER TABLE agents.run
  ADD CONSTRAINT agent_run_status_check CHECK (status IN ('queued', 'claimed', 'running', 'completed', 'failed', 'refused', 'cancelled')),
  -- A run its runner took says by whom and when; a queued or cancelled
  -- one neither (a run is cancelled only while queued).
  ADD CONSTRAINT agent_run_claimed_check CHECK ((status IN ('queued', 'cancelled')) = (claimed_by IS NULL)
    AND (status IN ('queued', 'cancelled')) = (claimed_at IS NULL)),
  -- A running or completed run names its session; a run not yet started
  -- names none. A failed or refused run names one if it had started.
  ADD CONSTRAINT agent_run_session_check CHECK (CASE WHEN status IN ('running', 'completed') THEN session_id IS NOT NULL
    WHEN status IN ('queued', 'claimed', 'cancelled') THEN session_id IS NULL ELSE true END),
  -- A completed, failed or refused run says when it ended; a failed or
  -- refused one also why, and no other does.
  ADD CONSTRAINT agent_run_ended_check CHECK ((status IN ('completed', 'failed', 'refused')) = (ended_at IS NOT NULL)),
  ADD CONSTRAINT agent_run_reason_given_check CHECK ((status IN ('failed', 'refused')) = (reason_code IS NOT NULL)
    AND (status IN ('failed', 'refused')) = (reason IS NOT NULL));

-- One run of an agent is queued or under way at a time in a tenant
-- (product owner, 2026-12-17: one queued or running run per agent).
DROP INDEX agents.agent_run_one_at_a_time;
CREATE UNIQUE INDEX agent_run_one_at_a_time ON agents.run (tenant_id, agent) WHERE status IN ('queued', 'claimed', 'running');
-- A session is started for one run at most; its end finds its run here.
CREATE UNIQUE INDEX agent_run_of_session ON agents.run (tenant_id, session_id) WHERE session_id IS NOT NULL;

-- A run that ended (cancelled, completed, failed or refused) changes no
-- more, by the owner either.
CREATE OR REPLACE FUNCTION agents.check_run_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status IN ('cancelled', 'completed', 'failed', 'refused') THEN
    RAISE EXCEPTION 'agent run %: it is %, so it changes no more (agent_run_ended_fixed)', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_run_ended_fixed';
  END IF;
  RETURN NEW;
END $$;

-- What was asked, by whom, when and its Operation still never change;
-- the claim, the session's start and the settlement set the new columns.
REVOKE UPDATE ON agents.run FROM erp_app;
GRANT UPDATE (status, cancelled_by, cancelled_at, claimed_by, claimed_at, session_id, ended_at, reason_code, reason, version, updated_by)
  ON agents.run TO erp_app;
