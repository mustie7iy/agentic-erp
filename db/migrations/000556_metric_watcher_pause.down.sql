-- A paused watcher, or one snoozed until an instant still to come, is
-- refused rather than reverted: the previous version would evaluate it
-- and raise the alerts its creator held (06 §6.4: a down migration loses
-- no data). A snooze that has ended holds nothing and goes with the
-- column.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM analytics.metric_watcher WHERE status = 'paused' OR snoozed_until > now()) THEN
    RAISE EXCEPTION 'paused or snoozed metric watchers exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (snoozed_until) ON analytics.metric_watcher FROM erp_app;
CREATE OR REPLACE FUNCTION analytics.check_metric_watcher_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status <> 'active' THEN
    RAISE EXCEPTION 'metric watcher %: a % watcher is not changed (metric_watcher_fixed)', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'metric_watcher_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE analytics.metric_watcher
  DROP CONSTRAINT metric_watcher_snooze,
  DROP COLUMN snoozed_until,
  DROP CONSTRAINT metric_watcher_status_check,
  ADD CONSTRAINT metric_watcher_status_check CHECK (status IN ('active', 'removed', 'failed'));
