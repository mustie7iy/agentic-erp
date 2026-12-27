-- migrate:no-transaction
-- lkb (ADR-0087 As built): the pick list of a company's assets finds a typed prefix of the
-- description, whatever the case, on description_norm (capitals; 000697).
-- text_pattern_ops, since the database's collation is not C and a plain
-- index answers no prefix. Built concurrently (06 §6.4); a failed build
-- leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY asset_description_prefix ON assets.asset (tenant_id, legal_entity_id, description_norm text_pattern_ops);
