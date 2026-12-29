-- migrate:no-transaction
-- lkk (ADR-0087 As built): the pick list of language tags lists the
-- languages the tenant's materials are described in, a handful among
-- many materials. With this index each language is found by one probe
-- (the next one after the last found), not by reading every material.
-- Built concurrently (06 §6.4); a failed build leaves an invalid index,
-- dropped by hand before the retry.
CREATE INDEX CONCURRENTLY material_default_language ON materials.material (tenant_id, description_language);
