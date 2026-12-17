-- Agent runs a person asks for (ADR-0086; product owner, 2026-12-17,
-- design A of the ask-an-agent plan, slice S1): a person asks through
-- the API for a run of a named recommending agent with its plain
-- parameters; the run is queued with its Operation for the agents'
-- runner, a process the operator runs with the agent's own token (later
-- slices), and the person who asked may cancel it while it is queued.
-- requested_by and cancelled_by are the identity context's, operation_id
-- the platform's: no foreign key leaves the schema (02 §2.1). Expand
-- only (06 §6.4): a new table and one permission.

-- agent is the command's name (erp agent <name>); which names may be
-- asked for, and with which parameters, is the application's allow-list
-- (ADR-0086 §3), not the database's. parameters are the names and string
-- values the agent declares. In this slice a run is queued, then perhaps
-- cancelled, once; the runner's slice adds the statuses it moves a run
-- through.
CREATE TABLE agents.run (
  tenant_id     uuid NOT NULL,
  id            uuid NOT NULL,
  agent         text NOT NULL CONSTRAINT agent_run_agent_check CHECK (agent ~ '^[a-z][a-z-]{0,39}$'),
  parameters    jsonb NOT NULL DEFAULT '{}' CONSTRAINT agent_run_parameters_check CHECK (jsonb_typeof(parameters) = 'object' AND length(parameters::text) <= 4000),
  status        text NOT NULL DEFAULT 'queued' CONSTRAINT agent_run_status_check CHECK (status IN ('queued', 'cancelled')),
  operation_id  uuid NOT NULL,       -- platform: the run's Operation (kind agents.run)
  requested_by  uuid NOT NULL,       -- identity context: the person who asked
  requested_at  timestamptz NOT NULL DEFAULT now(),
  cancelled_by  uuid,                -- identity context
  cancelled_at  timestamptz,
  version       integer NOT NULL DEFAULT 1 CONSTRAINT agent_run_version_check CHECK (version >= 1),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A cancelled run says when and by whom; any other says neither.
  CONSTRAINT agent_run_cancelled_check CHECK ((status = 'cancelled') = (cancelled_by IS NOT NULL) AND (status = 'cancelled') = (cancelled_at IS NOT NULL))
);
-- One run of an agent is queued at a time in a tenant (product owner,
-- 2026-12-17): a second request's insert meets the first's row.
CREATE UNIQUE INDEX agent_run_one_at_a_time ON agents.run (tenant_id, agent) WHERE status = 'queued';
-- A person's runs asked for today, which the daily number is counted on.
CREATE INDEX agent_run_by_requester ON agents.run (tenant_id, requested_by, requested_at);
-- The list: the tenant's runs, the latest first, in the order its pages are read.
CREATE INDEX agent_run_by_requested_at ON agents.run (tenant_id, requested_at, id);
CREATE TRIGGER agent_run_touch BEFORE UPDATE ON agents.run FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('agents.run'::regclass);

-- A cancelled run changes no more, by the owner either. What was asked,
-- by whom, when and its Operation never change (the grant names the
-- columns a cancellation sets), and no run is deleted.
CREATE FUNCTION agents.check_run_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'cancelled' THEN
    RAISE EXCEPTION 'agent run %: it is cancelled, so it changes no more (agent_run_ended_fixed)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_run_ended_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION agents.check_run_change() OWNER TO erp_owner;
CREATE TRIGGER agent_run_ended_fixed BEFORE UPDATE ON agents.run FOR EACH ROW EXECUTE FUNCTION agents.check_run_change();
REVOKE UPDATE ON agents.run FROM erp_app;
GRANT UPDATE (status, cancelled_by, cancelled_at, version, updated_by) ON agents.run TO erp_app;

-- Asking for a run of an agent (ADR-0086); runs are read with
-- agents.session.read. Granted to no role here: a tenant provisioned from
-- now on has it through its first administrator's role, which holds every
-- permission (identity.GrantEveryPermission); an existing tenant's
-- administrators grant it deliberately. Nobody gains access the day this
-- ships.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('agents.run.request', 'Ask for a run of a recommending agent and cancel one asked for', false);
