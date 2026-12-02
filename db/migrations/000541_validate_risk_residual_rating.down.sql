-- A validated check cannot be marked unvalidated again: the down restores
-- 000540's state by adding the five checks back NOT VALID.
ALTER TABLE grc.risk
  DROP CONSTRAINT risk_residual_likelihood_check,
  ADD CONSTRAINT risk_residual_likelihood_check CHECK (residual_likelihood BETWEEN 1 AND 5) NOT VALID,
  DROP CONSTRAINT risk_residual_impact_check,
  ADD CONSTRAINT risk_residual_impact_check CHECK (residual_impact BETWEEN 1 AND 5) NOT VALID,
  DROP CONSTRAINT risk_residual_rated_check,
  ADD CONSTRAINT risk_residual_rated_check CHECK ((residual_likelihood IS NULL) = (residual_impact IS NULL)) NOT VALID,
  DROP CONSTRAINT risk_residual_within_inherent,
  ADD CONSTRAINT risk_residual_within_inherent CHECK (residual_likelihood <= likelihood AND residual_impact <= impact) NOT VALID;
ALTER TABLE grc.risk_rating
  DROP CONSTRAINT risk_rating_kind_check,
  ADD CONSTRAINT risk_rating_kind_check CHECK (kind IN ('inherent', 'residual')) NOT VALID;
