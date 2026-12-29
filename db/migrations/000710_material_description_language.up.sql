-- migrate:no-transaction
-- lkk (ADR-0087 As built): the languages of the materials' further
-- descriptions that are not removed, each found by one probe for the
-- pick list of language tags, as material_default_language finds the
-- default descriptions' (000709). Built concurrently (06 §6.4); a failed
-- build leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY material_description_language ON materials.material_description (tenant_id, language) WHERE removed_at IS NULL;
