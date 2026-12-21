-- More characteristics of a profitability segment (V159; ADR-0075 As
-- built V159; 03-data-model §3.7): the customer's region, the company's
-- sales organization and the item's product group, beside the customer
-- and the item key (000590), as SAP's margin analysis keeps region, sales
-- organization and material group among a segment's characteristics
-- (from memory). The ledger derives them at posting; a row keeps what it
-- was written with, so a later change of a customer's address, a
-- company's sales organizations or a material's group changes no segment.
-- region: an ISO 3166 code, the customer's country and, when its legal
-- address names one, the subdivision (CA, CA-ON). sales_organization_id:
-- an org unit of the tenancy context, held by id without a foreign key
-- (02 §2.1). product_group: a material group (materials.material's
-- material_group_check).
-- Expand only (06 §6.4): nullable columns without a default; every row
-- keeps NULL. The checks are added NOT VALID, reading no row under the
-- ALTER's lock, and validated by 000597. A segment now names at least one
-- of the five characteristics: the wider check replaces 000590's.
ALTER TABLE ledger.profitability_segment
  ADD COLUMN region text,
  ADD COLUMN sales_organization_id uuid,
  ADD COLUMN product_group text,
  ADD CONSTRAINT profitability_segment_region_check CHECK (region ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$') NOT VALID,
  ADD CONSTRAINT profitability_segment_product_group_check CHECK (product_group ~ '^[A-Z0-9_-]{1,9}$') NOT VALID,
  ADD CONSTRAINT profitability_segment_characteristics CHECK (customer_id IS NOT NULL OR item_key IS NOT NULL OR region IS NOT NULL
    OR sales_organization_id IS NOT NULL OR product_group IS NOT NULL) NOT VALID,
  DROP CONSTRAINT profitability_segment_characteristic;
