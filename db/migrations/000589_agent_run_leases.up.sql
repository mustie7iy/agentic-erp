-- An agent run's lease (ADR-0086 S3; product owner, 2026-12-17): the
-- runner that claimed a run holds it while it renews its lease; a run
-- whose lease has passed was lost with its runner (stopped, killed, cut
-- off), and the agent that claimed it, started again, fails it
-- (agents.runner_lost), freeing the agent for the next run. lease_until
-- is the instant the hold ends unless renewed, set while the run is
-- claimed or running and at no other time. Expand only (06 §6.4): a new
-- column and a rule.
ALTER TABLE agents.run ADD COLUMN lease_until timestamptz;

-- A run claimed or running before this migration has held no lease: it
-- is given one that has already passed, so its agent's runner may fail
-- it as lost rather than it holding its agent for ever. Row-level
-- security is off so every tenant's runs are given theirs.
SET LOCAL row_security = off;
UPDATE agents.run SET lease_until = now(), version = version + 1 WHERE status IN ('claimed', 'running');

-- A run claimed or running holds a lease; any other none.
ALTER TABLE agents.run ADD CONSTRAINT agent_run_lease_check CHECK ((status IN ('claimed', 'running')) = (lease_until IS NOT NULL));

GRANT UPDATE (lease_until) ON agents.run TO erp_app;
