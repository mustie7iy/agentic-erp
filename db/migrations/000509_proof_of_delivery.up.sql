-- Proof of delivery of an outbound delivery (S2a2; ADR-0083 As built
-- S2a2; 03-data-model §3.36). Once a delivery's goods issue is posted, a
-- person records the customer's receipt of it: the day, who signed for
-- it at the customer if given, and per item what was received, with the
-- reason when less than issued; a correction replaces it. It changes no
-- stock and posts nothing. Once recorded, the delivery's goods issue and
-- its partial goods issues are not reversed. Expand only (06 §6.4): new
-- tables the previous version neither reads nor writes, a unique key
-- every delivery already keeps (its id is), and two guards that hold
-- only where a proof exists.

-- The key the proof's customer is checked against: the delivery's own.
ALTER TABLE shipping.outbound_delivery ADD CONSTRAINT outbound_delivery_customer_once UNIQUE (tenant_id, id, customer_id);

-- A delivery's proof of delivery, one per delivery: the customer (the
-- delivery's, so the name of who signed for it is the customer's personal
-- data, records' inventory), the day received, who signed for it if
-- given, and who recorded it last and when, their name as then.
-- Corrected in place; never deleted.
CREATE TABLE shipping.outbound_delivery_proof (
  tenant_id             uuid NOT NULL,
  outbound_delivery_id  uuid NOT NULL,
  customer_id           uuid NOT NULL,    -- partner context: the delivery's customer
  received_date         date NOT NULL,
  signed_by_name        text CONSTRAINT outbound_delivery_proof_signed_by_check CHECK (char_length(signed_by_name) BETWEEN 1 AND 80),
  recorded_at           timestamptz NOT NULL,
  recorded_by           uuid NOT NULL,
  recorded_by_name      text NOT NULL CONSTRAINT outbound_delivery_proof_recorded_by_check CHECK (char_length(recorded_by_name) BETWEEN 1 AND 200),
  PRIMARY KEY (tenant_id, outbound_delivery_id),
  CONSTRAINT outbound_delivery_proof_delivery_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, customer_id)
    REFERENCES shipping.outbound_delivery (tenant_id, id, customer_id)
);
-- A proof is of a delivery whose goods issue is posted and not reversed,
-- received on or after the goods issue's day.
CREATE FUNCTION shipping.outbound_delivery_proof_issued() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM shipping.outbound_delivery d
      WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.outbound_delivery_id AND d.status = 'goods_issued' AND NEW.received_date >= d.goods_issue_date) THEN
    RAISE EXCEPTION 'outbound delivery %: a proof of delivery is of a goods-issued delivery, received on or after its goods issue''s day', NEW.outbound_delivery_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_proof_issued';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION shipping.outbound_delivery_proof_issued() OWNER TO erp_owner;
CREATE CONSTRAINT TRIGGER outbound_delivery_proof_issued AFTER INSERT OR UPDATE ON shipping.outbound_delivery_proof
  FOR EACH ROW EXECUTE FUNCTION shipping.outbound_delivery_proof_issued();
CREATE TRIGGER outbound_delivery_proof_fixed BEFORE UPDATE OF tenant_id, outbound_delivery_id, customer_id OR DELETE
  ON shipping.outbound_delivery_proof FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('shipping.outbound_delivery_proof'::regclass);
GRANT UPDATE (received_date, signed_by_name, recorded_at, recorded_by, recorded_by_name) ON shipping.outbound_delivery_proof TO erp_app;

-- What the customer received of each item of the delivery, in the item's
-- unit, beside what the delivery's goods issues issued of it and were not
-- reversed when it was first recorded (they are not reversed after): at
-- most that, a reason naming why when less, none when all.
CREATE TABLE shipping.outbound_delivery_proof_item (
  tenant_id             uuid NOT NULL,
  outbound_delivery_id  uuid NOT NULL,
  item_no               integer NOT NULL,
  issued_quantity       numeric(20,6) NOT NULL CONSTRAINT outbound_delivery_proof_item_issued_check CHECK (issued_quantity >= 0),
  received_quantity     numeric(20,6) NOT NULL CONSTRAINT outbound_delivery_proof_item_received_check
                          CHECK (received_quantity >= 0 AND received_quantity <= issued_quantity),
  difference_reason     text CONSTRAINT outbound_delivery_proof_item_reason_check CHECK (difference_reason IN ('short', 'damaged')),
  PRIMARY KEY (tenant_id, outbound_delivery_id, item_no),
  CONSTRAINT outbound_delivery_proof_item_proof_fkey FOREIGN KEY (tenant_id, outbound_delivery_id)
    REFERENCES shipping.outbound_delivery_proof (tenant_id, outbound_delivery_id),
  CONSTRAINT outbound_delivery_proof_item_item_fkey FOREIGN KEY (tenant_id, outbound_delivery_id, item_no)
    REFERENCES shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no),
  CONSTRAINT outbound_delivery_proof_item_difference CHECK ((difference_reason IS NULL) = (received_quantity = issued_quantity))
);
CREATE TRIGGER outbound_delivery_proof_item_kept BEFORE UPDATE OF tenant_id, outbound_delivery_id, item_no, issued_quantity OR DELETE
  ON shipping.outbound_delivery_proof_item FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('shipping.outbound_delivery_proof_item'::regclass);
GRANT UPDATE (received_quantity, difference_reason) ON shipping.outbound_delivery_proof_item TO erp_app;

-- Once a proof is recorded, the delivery's goods issue is not reversed
-- (its status stays goods_issued) nor is any of its partial goods issues:
-- what the customer sends back is a return. The application refuses both
-- under the delivery's row lock first.
CREATE FUNCTION shipping.outbound_delivery_proof_kept() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  delivery CONSTANT uuid := (to_jsonb(NEW) ->> TG_ARGV[0])::uuid; -- the column naming the delivery: id or outbound_delivery_id
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_proof p WHERE p.tenant_id = NEW.tenant_id AND p.outbound_delivery_id = delivery) THEN
    RAISE EXCEPTION 'outbound delivery %: its proof of delivery is recorded, so its goods issues are not reversed', delivery
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_proof_kept';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION shipping.outbound_delivery_proof_kept() OWNER TO erp_owner;
CREATE TRIGGER outbound_delivery_proof_kept BEFORE UPDATE OF status ON shipping.outbound_delivery
  FOR EACH ROW WHEN (NEW.status IS DISTINCT FROM OLD.status) EXECUTE FUNCTION shipping.outbound_delivery_proof_kept('id');
CREATE TRIGGER outbound_delivery_partial_issue_proof_kept BEFORE UPDATE OF reversal_date ON shipping.outbound_delivery_partial_issue
  FOR EACH ROW WHEN (NEW.reversal_date IS DISTINCT FROM OLD.reversal_date) EXECUTE FUNCTION shipping.outbound_delivery_proof_kept('outbound_delivery_id');
