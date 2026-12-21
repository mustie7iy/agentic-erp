-- Prices taken over from SAP (V277; ADR-0067 As built V277; 03-data-model
-- §3.29): a migration run records the condition records it takes over as
-- price batches of a third origin, sap, beside a mass change and an upload
-- (000595), so a take-over is listed by its batch (listSalesPrices
-- batch_id) and the run's report names its batches. Expand only (06
-- §6.4): a CHECK widened, which the previous version never writes beyond.
ALTER TABLE sales.price_batch
  DROP CONSTRAINT price_batch_origin_check,
  ADD CONSTRAINT price_batch_origin_check CHECK (origin IN ('change', 'upload', 'sap'));
