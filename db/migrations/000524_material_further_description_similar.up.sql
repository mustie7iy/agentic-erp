-- migrate:no-transaction
-- S1b2 (ADR-0082 As built S1b2; 03-data-model §3.34): the duplicate
-- check finds the materials with a further description, in the new
-- material's language, similar to its default description (pg_trgm,
-- 000522). Partial: a removed description matches nothing. Built
-- concurrently (06 §6.4); a failed build leaves an invalid index, dropped
-- by hand before the retry.
CREATE INDEX CONCURRENTLY material_description_text_similar ON materials.material_description
  USING gist (tenant_id, language, description public.gist_trgm_ops) WHERE removed_at IS NULL;
