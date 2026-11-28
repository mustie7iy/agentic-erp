-- A metric watcher's plan category (ADR-0044 As built, the plan category
-- in the watchers; ADR-0077 §1; 03-data-model §3.23): a watcher of a
-- metric read from a plan names the category, by its code as a query
-- takes it (config.PlanCategoryCode), so every evaluation sets the
-- figures against that category's plan alone; null for any other metric,
-- which the application decides from the model. Set with the watcher and
-- never changed: erp_app's column grant for updates (000322) leaves it
-- out. Expand only (06 §6.4): a nullable column the previous version
-- neither reads nor writes; during a rollout the previous version
-- evaluates such a watcher without its category, which the semantic layer
-- refuses (422), leaving the watcher as it was.
ALTER TABLE analytics.metric_watcher
  ADD COLUMN plan_category text CONSTRAINT metric_watcher_plan_category_check CHECK (plan_category ~ '^[0-9A-Z_]{1,10}$');
