-- Validates the checks 000552 added NOT VALID (06 §6.4).
ALTER TABLE grc.risk VALIDATE CONSTRAINT risk_residual_likelihood_check;
ALTER TABLE grc.risk VALIDATE CONSTRAINT risk_residual_impact_check;
ALTER TABLE grc.risk VALIDATE CONSTRAINT risk_residual_rated_check;
ALTER TABLE grc.risk VALIDATE CONSTRAINT risk_residual_within_inherent;
ALTER TABLE grc.risk_rating VALIDATE CONSTRAINT risk_rating_kind_check;
