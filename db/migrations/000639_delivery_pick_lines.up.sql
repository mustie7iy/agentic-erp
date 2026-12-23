-- Batches named at picking (V400; ADR-0083 As built V400; 03-data-model
-- §3.36). A pick of an item of a batch-managed material may name the
-- batches what is picked and not issued leaves from, one line per batch;
-- the delivery's goods issue then issues them unless its body names the
-- item. Each pick of an item is numbered (outbound_delivery_item.pick_no,
-- 0 before the first): the item's lines are those of its current pick,
-- and a pick naming none, or a partial goods issue of the item, moves the
-- number on, so earlier lines are kept, never changed or deleted (the
-- application deletes nothing, 000001's secure_table). batch_id is the
-- inventory context's batch, by id, with its number as the reader needs
-- it: no foreign key leaves a schema but ref's (02 §2.1). Expand only
-- (06 §6.4): a column with a default the previous version neither reads
-- nor writes, and a new table.
ALTER TABLE shipping.outbound_delivery_item ADD COLUMN pick_no integer NOT NULL DEFAULT 0;
GRANT UPDATE (pick_no) ON shipping.outbound_delivery_item TO erp_app;

CREATE TABLE shipping.outbound_delivery_pick_line (
  tenant_id             uuid NOT NULL,
  outbound_delivery_id  uuid NOT NULL,
  item_no               integer NOT NULL,
  pick_no               integer NOT NULL CONSTRAINT outbound_delivery_pick_line_pick_no_check CHECK (pick_no >= 1),
  -- One per batch, at most a request's 100 lines of an item.
  line_no               smallint NOT NULL CONSTRAINT outbound_delivery_pick_line_no_check CHECK (line_no BETWEEN 1 AND 100),
  quantity              numeric(20,6) NOT NULL CONSTRAINT outbound_delivery_pick_line_quantity_check CHECK (quantity > 0),
  batch_id              uuid NOT NULL,    -- inventory context: inventory.batch
  batch_number          text NOT NULL,    -- inventory.batch.number
  PRIMARY KEY (tenant_id, outbound_delivery_id, item_no, pick_no, line_no),
  CONSTRAINT outbound_delivery_pick_line_batch_once UNIQUE (tenant_id, outbound_delivery_id, item_no, pick_no, batch_id),
  CONSTRAINT outbound_delivery_pick_line_item_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, item_no)
    REFERENCES shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no)
);
CREATE TRIGGER outbound_delivery_pick_line_insert_only BEFORE UPDATE OR DELETE ON shipping.outbound_delivery_pick_line
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('shipping.outbound_delivery_pick_line'::regclass);
