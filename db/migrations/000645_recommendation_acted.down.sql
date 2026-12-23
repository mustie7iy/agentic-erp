-- A recommendation that names what its acceptance did, which the previous
-- version cannot hold, is refused rather than dropped (06 §6.4: a down
-- migration loses no data). The guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM agents.recommendation WHERE acted_object_id IS NOT NULL) THEN
    RAISE EXCEPTION 'recommendations naming what their acceptance did exist; the previous version cannot hold them'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE agents.recommendation
  DROP CONSTRAINT recommendation_acted,
  DROP COLUMN acted_object_id,
  DROP COLUMN acted_object_type;
