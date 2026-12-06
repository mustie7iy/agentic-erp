-- Planning on accounts without a center (V169; ADR-0050 §8, As built
-- "Plan on accounts without a center"): a plan line names a cost center,
-- a profit center or neither, the account's plan of the company as a
-- whole. plan_line_once already keeps one current line per category,
-- company, year, centers, account and period with its centers NULLS NOT
-- DISTINCT (000164), so one line without a center per account and period.
-- Expand only (06 §6.4): a wider check, added NOT VALID (000573 validates
-- it), so no scan runs under this ALTER's lock. The previous version
-- writes no such line; its reads by cost center and by profit center
-- name the center's column, so they leave such a line out, and only
-- analytics' plan lines would count one as a profit center's until the
-- update completes.
ALTER TABLE controlling.plan_line DROP CONSTRAINT plan_line_one_center;
ALTER TABLE controlling.plan_line ADD CONSTRAINT plan_line_at_most_one_center
  CHECK (num_nonnulls(cost_center_id, profit_center_id) <= 1) NOT VALID;
