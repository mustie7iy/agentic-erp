-- migrate:no-transaction
-- S1b2 (ADR-0082 As built S1b2; 03-data-model §3.34): the duplicate
-- check finds the tenant's materials whose default description is
-- similar to a new one's (pg_trgm's % operator, 000522), through this
-- index rather than by reading every material of the tenant. GiST, so
-- tenant_id leads it (btree_gist, 000001). Built concurrently (06 §6.4);
-- a failed build leaves an invalid index, dropped by hand before the
-- retry.
CREATE INDEX CONCURRENTLY material_description_similar ON materials.material USING gist (tenant_id, description public.gist_trgm_ops);
