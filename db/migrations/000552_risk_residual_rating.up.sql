-- Inherent and residual ratings of a risk (T98f; ADR-0078 §15, As built
-- T98f; 03-data-model §3.31). A risk is rated on the scale the register
-- has (likelihood and impact from 1 to 5, their product the score) twice:
-- before its controls (inherent) and after them (residual). The rating a
-- risk carries today is its inherent one: its likelihood and impact keep
-- their columns and their meaning, and every rating recorded before this
-- migration is an inherent rating. The residual rating is empty until a
-- person rates it; none is derived or invented.
--
-- Expand only (06 §6.4): nullable columns and a column with a constant
-- default, which rewrite nothing; their checks are added NOT VALID and
-- validated by 000553. The previous version neither reads nor writes the
-- residual columns, and its ratings are recorded as inherent ones by the
-- default, which is what they are. During the rolling upgrade a rating
-- of the previous version that would set the inherent rating below a
-- residual one is refused by risk_residual_within_inherent, as the new
-- version refuses it.

-- The residual rating of a risk: the latest residual rating's likelihood
-- and impact, from 1 to 5 each, given together; neither above the
-- inherent one's, since controls lower a risk and never raise it.
ALTER TABLE grc.risk
  ADD COLUMN residual_likelihood smallint,
  ADD COLUMN residual_impact smallint,
  ADD CONSTRAINT risk_residual_likelihood_check CHECK (residual_likelihood BETWEEN 1 AND 5) NOT VALID,
  ADD CONSTRAINT risk_residual_impact_check CHECK (residual_impact BETWEEN 1 AND 5) NOT VALID,
  ADD CONSTRAINT risk_residual_rated_check CHECK ((residual_likelihood IS NULL) = (residual_impact IS NULL)) NOT VALID,
  ADD CONSTRAINT risk_residual_within_inherent CHECK (residual_likelihood <= likelihood AND residual_impact <= impact) NOT VALID;
-- A residual rating sets them; nothing else of a risk changes with it.
GRANT UPDATE (residual_likelihood, residual_impact) ON grc.risk TO erp_app;
-- The register by residual score, the highest first, a risk not rated
-- residually last (as 0), then by title, in the order its pages are read.
CREATE INDEX risk_by_residual_score ON grc.risk (tenant_id, (coalesce(residual_likelihood * residual_impact, 0)) DESC, title, id);

-- Which of the two a rating is. The ratings before this migration are
-- inherent: the default says so for them and for the previous version's.
ALTER TABLE grc.risk_rating
  ADD COLUMN kind text NOT NULL DEFAULT 'inherent',
  ADD CONSTRAINT risk_rating_kind_check CHECK (kind IN ('inherent', 'residual')) NOT VALID;
-- A risk's latest rating of each kind, which its reads take its rater and
-- time from.
CREATE INDEX risk_rating_latest_of_kind ON grc.risk_rating (tenant_id, risk_id, kind, id DESC);
