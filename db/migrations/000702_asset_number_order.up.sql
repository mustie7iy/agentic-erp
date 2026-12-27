-- migrate:no-transaction
-- lkb (ADR-0087 As built): the pick list of a company's assets is in the byte
-- order of the number, which the page after a number is read by; the
-- key on the number is in the database's collation and gives another.
-- This index gives the list its order, so a page reads its own rows and
-- not every row to sort them. Built concurrently (06 §6.4); a failed
-- build leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY asset_number_order ON assets.asset (tenant_id, legal_entity_id, asset_number COLLATE "C");
