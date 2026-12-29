-- migrate:no-transaction
-- lkk (ADR-0087 As built): the pick list of item keys is in the byte
-- order of the key, each key once, and a page is the keys after the one
-- before. This index gives that order for the tenant, with the company
-- beside the key so that a company's keys, or those of the companies a
-- person may act in, are told apart without reading the record; a page
-- reads its own keys and not every record to sort them. Built
-- concurrently (06 §6.4); a failed build leaves an invalid index, dropped
-- by hand before the retry.
CREATE INDEX CONCURRENTLY price_item_key_order ON sales.price (tenant_id, item_key COLLATE "C", legal_entity_id);
