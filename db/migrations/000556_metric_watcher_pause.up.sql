-- A metric watcher paused and snoozed (T96c; ADR-0077 As built, pausing
-- and snoozing; 03-data-model §3.23). A watcher is `paused` until its
-- creator resumes it; an active one may be snoozed until an instant
-- (`snoozed_until`), after which it is evaluated again with no action. A
-- held watcher raises no alert. Both are the creator's changes, at the
-- next version, as removing is. Expand only (06 §6.4): a nullable column,
-- a wider status check and a trigger that lets a paused watcher change;
-- the previous version writes nothing the new checks refuse, reads a
-- paused watcher as one it neither evaluates nor removes (409
-- analytics.watcher_inactive), and during a rollout evaluates a snoozed
-- watcher after a refresh, as before the snooze.

-- A snooze holds an active watcher alone: pausing, removing and failing
-- end it.
ALTER TABLE analytics.metric_watcher
  ADD COLUMN snoozed_until timestamptz,
  DROP CONSTRAINT metric_watcher_status_check,
  ADD CONSTRAINT metric_watcher_status_check CHECK (status IN ('active', 'paused', 'removed', 'failed')),
  ADD CONSTRAINT metric_watcher_snooze CHECK (snoozed_until IS NULL OR status = 'active');

-- A paused watcher changes too (it is resumed, removed or failed); a
-- removed or failed one stays fixed: that was its last change.
CREATE OR REPLACE FUNCTION analytics.check_metric_watcher_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status NOT IN ('active', 'paused') THEN
    RAISE EXCEPTION 'metric watcher %: a % watcher is not changed (metric_watcher_fixed)', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'metric_watcher_fixed';
  END IF;
  RETURN NEW;
END $$;

GRANT UPDATE (snoozed_until) ON analytics.metric_watcher TO erp_app;
