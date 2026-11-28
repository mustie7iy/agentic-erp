-- A watcher naming a plan category is refused rather than dropped: the
-- previous version cannot hold its category, and would evaluate it
-- against no plan (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM analytics.metric_watcher WHERE plan_category IS NOT NULL) THEN
    RAISE EXCEPTION 'metric watchers naming a plan category exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE analytics.metric_watcher DROP COLUMN plan_category;
