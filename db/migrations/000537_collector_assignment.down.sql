-- The previous version neither reads nor writes collector assignments, but
-- an assignment, in force or removed, is the record of who was to work a
-- customer, so one is refused rather than dropped (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM collections.collector_assignment) THEN
    RAISE EXCEPTION 'collector assignments exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'collections.collector.assign' OR permission_b = 'collections.collector.assign';
DELETE FROM identity.role_permission WHERE permission_code = 'collections.collector.assign';
DELETE FROM ref.permission WHERE code = 'collections.collector.assign';
DROP TABLE collections.collector_assignment;
DROP FUNCTION collections.check_collector_assignment_change();
