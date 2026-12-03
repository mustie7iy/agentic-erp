-- Residual ratings, which the previous version cannot hold, are refused
-- rather than dropped (06 §6.4: a down migration loses no data). A risk
-- rated residually has a residual rating in its history, so the history
-- alone is checked.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM grc.risk_rating WHERE kind = 'residual') THEN
    RAISE EXCEPTION 'residual ratings of risks exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP INDEX grc.risk_rating_latest_of_kind;
ALTER TABLE grc.risk_rating DROP COLUMN kind;
DROP INDEX grc.risk_by_residual_score;
ALTER TABLE grc.risk DROP COLUMN residual_likelihood, DROP COLUMN residual_impact;
