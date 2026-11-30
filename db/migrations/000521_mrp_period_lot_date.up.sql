-- A period lot's date (ADR-0084 As built, a period lot's date; 03-data-model
-- §3.37): a material's planning data at a plant dates the lots of a
-- period procedure (`daily`, `weekly`, `monthly`) by `period_lot_date`:
-- `first_requirement`, each period's first requirement date, as every
-- plan was dated before and the default; or `period_start`, the
-- period's first day, the run's day when that is later (SAP's scheduling
-- of a period lot size, from memory). The other procedures' lots are
-- needed by the run's day, so they take the default alone
-- (material_plan_period_lot_date_fields). A run line keeps the setting it
-- dated a period-sized line's lots by; null on the other lines, and on
-- every line of a server before.
--
-- Expand only (06 §6.4): a column with a default and a nullable one,
-- which the release before neither writes nor reads. During a rolling
-- upgrade a worker of that release dates every period lot by its first
-- requirement date and writes no period_lot_date, and a change of such a
-- plan to a procedure not by period fails on the check (an internal error
-- there, nothing written); both end with the upgrade.
ALTER TABLE mrp.material_plan
  ADD COLUMN period_lot_date text NOT NULL DEFAULT 'first_requirement'
    CONSTRAINT material_plan_period_lot_date_check CHECK (period_lot_date IN ('first_requirement', 'period_start')),
  ADD CONSTRAINT material_plan_period_lot_date_fields
    CHECK (period_lot_date = 'first_requirement' OR lot_size IN ('daily', 'weekly', 'monthly'));
ALTER TABLE mrp.run_line
  ADD COLUMN period_lot_date text
    CONSTRAINT run_line_period_lot_date_check CHECK (period_lot_date IN ('first_requirement', 'period_start')),
  ADD CONSTRAINT run_line_period_lot_date_fields CHECK (period_lot_date IS NULL OR lot_size IN ('daily', 'weekly', 'monthly'));
