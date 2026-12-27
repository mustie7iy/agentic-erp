-- migrate:no-transaction
-- lkb (ADR-0087 As built): the pick list of materials finds a typed prefix of the number, whatever
-- the case, on number_norm (capitals; 000695).
-- text_pattern_ops, since the database's collation is not C and a plain
-- index answers no prefix. Built concurrently (06 §6.4); a failed build
-- leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY material_number_prefix ON materials.material (tenant_id, number_norm text_pattern_ops);
