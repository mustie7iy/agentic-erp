-- Mass price changes and price uploads (V276; ADR-0067 As built V276;
-- 03-data-model §3.29): a pricing analyst records many price records at
-- once, either changed from the records valid on a day by a percentage or
-- an amount, or loaded from a CSV file. Each batch is recorded once, with
-- its company, its origin, its reason and how many records it wrote, and
-- each record it wrote names it (batch_id), so the records of a batch are
-- found by it and a batch is never more than what it recorded. Records
-- stay insert-only (000294): a change is new records valid from its day,
-- which determination prefers by their later valid_from. legal_entity_id
-- is the tenancy context's: no foreign key leaves the schema (02 §2.1).
-- Expand only (06 §6.4): a new table and a column the previous version
-- neither reads nor writes, null on its rows.
CREATE TABLE sales.price_batch (
  tenant_id        uuid NOT NULL,
  id               uuid NOT NULL,
  legal_entity_id  uuid NOT NULL,       -- tenancy context
  origin           text NOT NULL CONSTRAINT price_batch_origin_check CHECK (origin IN ('change', 'upload')),
  reason           text NOT NULL CONSTRAINT price_batch_reason_check CHECK (btrim(reason) <> '' AND length(reason) <= 200),
  records          integer NOT NULL CONSTRAINT price_batch_records_check CHECK (records BETWEEN 1 AND 5000),
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, id)
);
-- A batch is what was recorded: it is never changed or deleted.
CREATE TRIGGER price_batch_immutable BEFORE UPDATE OR DELETE ON sales.price_batch
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('sales.price_batch'::regclass);

ALTER TABLE sales.price
  ADD COLUMN batch_id uuid,
  ADD CONSTRAINT price_batch_fk FOREIGN KEY (tenant_id, batch_id) REFERENCES sales.price_batch (tenant_id, id);
-- The records of a batch, in the order the list pages them.
CREATE INDEX price_by_batch ON sales.price (tenant_id, batch_id, item_key, id) WHERE batch_id IS NOT NULL;
