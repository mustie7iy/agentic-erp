-- migrate:no-transaction
-- lkk (ADR-0087 As built): the pick list of item keys finds a typed
-- prefix of an active catalog item's key, whatever the case, on
-- item_key_norm (capitals; 000704), as price_item_key_prefix does for the
-- price records (000705). A retired item's key is not offered, so it is
-- not indexed. Built concurrently (06 §6.4); a failed build leaves an
-- invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY catalog_item_key_prefix ON procurement.catalog_item (tenant_id, item_key_norm text_pattern_ops) WHERE status = 'active';
