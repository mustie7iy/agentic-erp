-- Open sales orders taken over from SAP (V258; ADR-0067 As built V258;
-- 03-data-model §3.29): a migration run creates each open order SAP holds
-- as a confirmed order of the platform and keeps the number it had in
-- SAP (VBAK-VBELN, without its leading zeros) as the order's reference,
-- null for an order created here. One SAP order gives one order of a
-- company: the run's external reference already says so, and the index
-- holds it should a reference be lost. Set when the order is inserted
-- and never changed: the column is not granted for update. Expand only
-- (06 §6.4): a nullable column and a partial unique index, which the
-- previous version neither reads nor writes.
ALTER TABLE sales.sales_order
  ADD COLUMN source_document_number text
    CONSTRAINT sales_order_source_document_number_check CHECK (btrim(source_document_number) <> '' AND length(source_document_number) <= 35);
CREATE UNIQUE INDEX sales_order_one_per_source_document ON sales.sales_order (tenant_id, legal_entity_id, source_document_number)
  WHERE source_document_number IS NOT NULL;
