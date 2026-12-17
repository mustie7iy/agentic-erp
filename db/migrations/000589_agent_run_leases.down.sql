-- The previous release knows no lease: a run claimed or running now
-- would lose the instant its runner's hold ends, so the down refuses
-- rather than losing it (06 §6.4: a down migration loses no data). A
-- run that ended holds no lease, so nothing else is lost. Row-level
-- security is off so every tenant's rows are read.
SET LOCAL row_security = off;
DO $$
BEGIN
  IF EXISTS (SELECT FROM agents.run WHERE lease_until IS NOT NULL) THEN
    RAISE EXCEPTION 'agent runs hold leases; 000589 cannot be reverted without losing them (agent_run_leases_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'agent_run_leases_kept';
  END IF;
END $$;

REVOKE UPDATE (lease_until) ON agents.run FROM erp_app;
ALTER TABLE agents.run DROP CONSTRAINT agent_run_lease_check, DROP COLUMN lease_until;
