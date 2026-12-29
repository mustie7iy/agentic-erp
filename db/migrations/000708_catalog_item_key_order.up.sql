-- migrate:no-transaction
-- lkk (ADR-0087 As built): the active catalog items' keys in the byte
-- order the pick list of item keys is paged by, the company beside the
-- key, as price_item_key_order has the price records' (000706). Built
-- concurrently (06 §6.4); a failed build leaves an invalid index, dropped
-- by hand before the retry.
CREATE INDEX CONCURRENTLY catalog_item_key_order ON procurement.catalog_item (tenant_id, item_key COLLATE "C", legal_entity_id) WHERE status = 'active';
