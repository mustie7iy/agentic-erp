-- Reverts 000585: tenants' names are no longer unique. Nothing is lost:
-- the index held no data of its own.
DROP INDEX tenancy.tenant_name_live;
DROP FUNCTION tenancy.tenant_name_key(text);
