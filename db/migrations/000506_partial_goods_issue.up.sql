-- Partial goods issue of an outbound delivery (S2b5; ADR-0083 As built
-- S2b5; 03-data-model §3.36, §3.29). While a delivery is created, a
-- person posts goods issues of part of its picked quantities, each a
-- material document (601) of its own with the sales delivery it writes;
-- its goods issue (S2b1) issues the rest and closes it. Each partial
-- issue is reversed on its own (602), its quantity open on the order
-- again. Expand only (06 §6.4): new tables the previous version neither
-- reads nor writes, a trigger function widened to a version-only move,
-- and sales.delivery's one goods issue per outbound delivery replaced by
-- one per material document, which every row the previous version wrote
-- keeps.

-- A partial goods issue: numbered from 1 within its delivery, posted on
-- the company's date, naming its 601 and the cost's currency (the
-- company's); once reversed, the reversal's day and 602, on or after its
-- own day. Written once; only its reversal is set, once.
CREATE TABLE shipping.outbound_delivery_partial_issue (
  tenant_id                          uuid NOT NULL,
  outbound_delivery_id               uuid NOT NULL,
  issue_no                           smallint NOT NULL CONSTRAINT outbound_delivery_partial_issue_no_check CHECK (issue_no BETWEEN 1 AND 999),
  goods_issue_date                   date NOT NULL,
  material_document_id               uuid NOT NULL,  -- inventory context: the 601
  material_document_number           text NOT NULL CONSTRAINT outbound_delivery_partial_issue_document_number_check
                                       CHECK (length(material_document_number) BETWEEN 1 AND 40),
  currency                           text NOT NULL CONSTRAINT outbound_delivery_partial_issue_currency_fkey REFERENCES ref.currency,
  reversal_date                      date,
  reversal_material_document_id      uuid,           -- inventory context: the 602
  reversal_material_document_number  text CONSTRAINT outbound_delivery_partial_issue_reversal_number_check
                                       CHECK (length(reversal_material_document_number) BETWEEN 1 AND 40),
  created_at                         timestamptz NOT NULL DEFAULT now(),
  created_by                         uuid NOT NULL,
  PRIMARY KEY (tenant_id, outbound_delivery_id, issue_no),
  -- A goods issue's document is one partial issue's.
  CONSTRAINT outbound_delivery_partial_issue_document_once UNIQUE (tenant_id, material_document_id),
  CONSTRAINT outbound_delivery_partial_issue_delivery_fkey FOREIGN KEY (tenant_id, outbound_delivery_id)
    REFERENCES shipping.outbound_delivery (tenant_id, id),
  CONSTRAINT outbound_delivery_partial_issue_reversal CHECK ((reversal_date IS NULL) = (reversal_material_document_id IS NULL)
    AND (reversal_date IS NULL) = (reversal_material_document_number IS NULL) AND (reversal_date IS NULL OR reversal_date >= goods_issue_date))
);
-- Only the reversal is written after the insert, once; nothing is deleted.
CREATE FUNCTION shipping.outbound_delivery_partial_issue_kept() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  reversal CONSTANT text[] := ARRAY['reversal_date', 'reversal_material_document_id', 'reversal_material_document_number'];
BEGIN
  IF TG_OP = 'DELETE' OR OLD.reversal_date IS NOT NULL OR to_jsonb(NEW) - reversal <> to_jsonb(OLD) - reversal THEN
    RAISE EXCEPTION 'partial goods issue % of outbound delivery %: written once, its reversal once', OLD.issue_no, OLD.outbound_delivery_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_partial_issue_kept';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION shipping.outbound_delivery_partial_issue_kept() OWNER TO erp_owner;
CREATE TRIGGER outbound_delivery_partial_issue_kept BEFORE UPDATE OR DELETE ON shipping.outbound_delivery_partial_issue
  FOR EACH ROW EXECUTE FUNCTION shipping.outbound_delivery_partial_issue_kept();
SELECT platform.secure_table('shipping.outbound_delivery_partial_issue'::regclass);
GRANT UPDATE (reversal_date, reversal_material_document_id, reversal_material_document_number) ON shipping.outbound_delivery_partial_issue TO erp_app;

-- What a partial goods issue issued of a delivery's item, in the item's
-- unit, and what that took from the stock, in the issue's currency.
-- Insert-only.
CREATE TABLE shipping.outbound_delivery_partial_issue_item (
  tenant_id             uuid NOT NULL,
  outbound_delivery_id  uuid NOT NULL,
  issue_no              smallint NOT NULL,
  item_no               integer NOT NULL,
  quantity              numeric(20,6) NOT NULL CONSTRAINT outbound_delivery_partial_issue_item_quantity_check CHECK (quantity > 0),
  cost_amount           bigint NOT NULL CONSTRAINT outbound_delivery_partial_issue_item_cost_check CHECK (cost_amount >= 0),
  PRIMARY KEY (tenant_id, outbound_delivery_id, issue_no, item_no),
  CONSTRAINT outbound_delivery_partial_issue_item_issue_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, issue_no)
    REFERENCES shipping.outbound_delivery_partial_issue (tenant_id, outbound_delivery_id, issue_no),
  CONSTRAINT outbound_delivery_partial_issue_item_item_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, item_no)
    REFERENCES shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no)
);
CREATE TRIGGER outbound_delivery_partial_issue_item_insert_only BEFORE UPDATE OR DELETE ON shipping.outbound_delivery_partial_issue_item
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('shipping.outbound_delivery_partial_issue_item'::regclass);

-- A delivery's partial goods issues take, of each item, at most what is
-- picked of it, and only while the delivery is created; picking again
-- keeps at least what they took (reversed ones included: their quantity
-- went back to the order, not to the delivery). The application checks
-- both under the delivery's row lock first.
CREATE FUNCTION shipping.outbound_delivery_partial_issue_picked() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_TABLE_NAME = 'outbound_delivery_partial_issue_item' AND NOT EXISTS (SELECT FROM shipping.outbound_delivery d
      WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.outbound_delivery_id AND d.status = 'created') THEN
    RAISE EXCEPTION 'outbound delivery %: its goods issue is posted, so it takes no partial goods issue', NEW.outbound_delivery_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_partial_issue_open';
  END IF;
  IF (SELECT i.picked_quantity FROM shipping.outbound_delivery_item i
      WHERE i.tenant_id = NEW.tenant_id AND i.outbound_delivery_id = NEW.outbound_delivery_id AND i.item_no = NEW.item_no)
     < (SELECT coalesce(sum(q.quantity), 0) FROM shipping.outbound_delivery_partial_issue_item q
      WHERE q.tenant_id = NEW.tenant_id AND q.outbound_delivery_id = NEW.outbound_delivery_id AND q.item_no = NEW.item_no) THEN
    RAISE EXCEPTION 'outbound delivery %: item % has less picked than its partial goods issues took', NEW.outbound_delivery_id, NEW.item_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_partial_issue_picked';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION shipping.outbound_delivery_partial_issue_picked() OWNER TO erp_owner;
CREATE CONSTRAINT TRIGGER outbound_delivery_partial_issue_picked AFTER INSERT ON shipping.outbound_delivery_partial_issue_item
  FOR EACH ROW EXECUTE FUNCTION shipping.outbound_delivery_partial_issue_picked();
CREATE CONSTRAINT TRIGGER outbound_delivery_item_picked_issued AFTER UPDATE OF picked_quantity ON shipping.outbound_delivery_item
  FOR EACH ROW EXECUTE FUNCTION shipping.outbound_delivery_partial_issue_picked();

-- What a line of a partial goods issue's 601 issued of an item of a
-- batch-managed or serial-managed material, as the goods issue's lines
-- (000491) are: its quantity in the item's unit, the batch by id and
-- number and its units' serial numbers, sorted. Insert-only.
CREATE TABLE shipping.outbound_delivery_partial_issue_line (
  tenant_id             uuid NOT NULL,
  outbound_delivery_id  uuid NOT NULL,
  issue_no              smallint NOT NULL,
  line_no               smallint NOT NULL CONSTRAINT outbound_delivery_partial_issue_line_no_check CHECK (line_no BETWEEN 1 AND 200),
  item_no               integer NOT NULL,
  quantity              numeric(20,6) NOT NULL CONSTRAINT outbound_delivery_partial_issue_line_quantity_check CHECK (quantity > 0),
  batch_id              uuid,    -- inventory context: inventory.batch
  batch_number          text,    -- inventory.batch.number
  serial_numbers        text[],
  PRIMARY KEY (tenant_id, outbound_delivery_id, issue_no, line_no),
  CONSTRAINT outbound_delivery_partial_issue_line_item_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, issue_no, item_no)
    REFERENCES shipping.outbound_delivery_partial_issue_item (tenant_id, outbound_delivery_id, issue_no, item_no),
  CONSTRAINT outbound_delivery_partial_issue_line_batch CHECK ((batch_id IS NULL) = (batch_number IS NULL)),
  CONSTRAINT outbound_delivery_partial_issue_line_tracked CHECK (batch_id IS NOT NULL OR serial_numbers IS NOT NULL),
  CONSTRAINT outbound_delivery_partial_issue_line_serial_numbers CHECK (cardinality(serial_numbers) BETWEEN 1 AND 1000)
);
CREATE TRIGGER outbound_delivery_partial_issue_line_insert_only BEFORE UPDATE OR DELETE ON shipping.outbound_delivery_partial_issue_line
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('shipping.outbound_delivery_partial_issue_line'::regclass);

-- 000471's rule, which also lets the version move alone once the goods
-- issue is posted: a partial goods issue's reversal changes the delivery
-- by its own row and moves the delivery's version.
CREATE OR REPLACE FUNCTION shipping.outbound_delivery_open() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  shipment CONSTANT text[] := ARRAY['shipment_number', 'carrier_code', 'freight_amount', 'freight_currency', 'shipment_recorded_at', 'version',
    'updated_by', 'updated_at'];
  reversal CONSTANT text[] := ARRAY['status', 'goods_issue_reversal_date', 'reversal_material_document_id', 'reversal_material_document_number',
    'version', 'updated_by', 'updated_at'];
  touched CONSTANT text[] := ARRAY['version', 'updated_by', 'updated_at'];
BEGIN
  IF OLD.shipment_number IS NOT NULL AND (NEW.shipment_number, NEW.carrier_code, NEW.freight_amount, NEW.freight_currency, NEW.shipment_recorded_at)
       IS DISTINCT FROM (OLD.shipment_number, OLD.carrier_code, OLD.freight_amount, OLD.freight_currency, OLD.shipment_recorded_at) THEN
    RAISE EXCEPTION 'outbound delivery %: its shipment is recorded, so it changes no more', OLD.number
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_shipment_kept';
  END IF;
  IF OLD.status <> 'created' AND NOT (OLD.shipment_number IS NULL AND NEW.shipment_number IS NOT NULL
       AND to_jsonb(NEW) - shipment = to_jsonb(OLD) - shipment)
     AND NOT (OLD.status = 'goods_issued' AND NEW.status = 'goods_issue_reversed' AND to_jsonb(NEW) - reversal = to_jsonb(OLD) - reversal)
     AND NOT (NEW.version > OLD.version AND to_jsonb(NEW) - touched = to_jsonb(OLD) - touched) THEN
    RAISE EXCEPTION 'outbound delivery %: its goods issue is posted, so it changes no more', OLD.number
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_issued_fixed';
  END IF;
  RETURN NEW;
END $$;

-- A goods issue's sales delivery is one per material document (601), so
-- an outbound delivery's partial goods issues and its goods issue each
-- deliver once.
ALTER TABLE sales.delivery
  DROP CONSTRAINT delivery_outbound_delivery_once,
  ADD CONSTRAINT delivery_material_document_once UNIQUE (tenant_id, material_document_id);
