-- A return to the supplier names the goods receipt it gives goods back
-- of (V376; ADR-0082 As built V376; 03-data-model §3.9): a 122's item may
-- name an item of a goods receipt (101) of the same purchase order item
-- (receipt_movement_id, receipt_item_no), which values the return at that
-- receipt's value; its reversal's (123) item names it too, so what the
-- items naming a receipt item add up to is what is still returned of it,
-- never more than it received (SAP's return with reference to the
-- material document, MIGO's 122, from memory). Expand only (06 §6.4):
-- nullable columns the previous version neither reads nor writes, whose
-- constraints it always passes, the pair's check and foreign key added
-- NOT VALID (validated by 000595).
ALTER TABLE procurement.goods_movement_item
  ADD COLUMN receipt_movement_id uuid,
  ADD COLUMN receipt_item_no integer,
  ADD CONSTRAINT goods_movement_item_receipt_pair CHECK ((receipt_movement_id IS NULL) = (receipt_item_no IS NULL)) NOT VALID,
  ADD CONSTRAINT goods_movement_item_receipt_fkey FOREIGN KEY (tenant_id, receipt_movement_id, receipt_item_no)
    REFERENCES procurement.goods_movement_item (tenant_id, goods_movement_id, item_no) NOT VALID;
CREATE INDEX goods_movement_item_by_receipt ON procurement.goods_movement_item (tenant_id, receipt_movement_id, receipt_item_no)
  WHERE receipt_movement_id IS NOT NULL;

-- Only a return (122) and its reversal (123) name a receipt, an item of a
-- 101 of the same purchase order item; what the items naming it move
-- together never takes more back than it received. The purchase order
-- item's row lock, which check_receipt takes first (the triggers fire in
-- name order), serializes the movements of one receipt item.
CREATE FUNCTION procurement.check_returned_receipt() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE t text; r record; net numeric;
BEGIN
  IF NEW.receipt_movement_id IS NULL THEN
    RETURN NULL;
  END IF;
  SELECT movement_type INTO t FROM procurement.goods_movement WHERE tenant_id = NEW.tenant_id AND id = NEW.goods_movement_id;
  SELECT m.movement_type, i.purchase_order_id, i.po_item_no, i.quantity INTO r
  FROM procurement.goods_movement_item i JOIN procurement.goods_movement m ON m.tenant_id = i.tenant_id AND m.id = i.goods_movement_id
  WHERE i.tenant_id = NEW.tenant_id AND i.goods_movement_id = NEW.receipt_movement_id AND i.item_no = NEW.receipt_item_no;
  IF t NOT IN ('122', '123') OR r.movement_type IS DISTINCT FROM '101' OR r.purchase_order_id <> NEW.purchase_order_id
      OR r.po_item_no <> NEW.po_item_no THEN
    RAISE EXCEPTION 'only a return or its reversal names a goods receipt of its own purchase order item'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'goods_movement_item_returned_receipt';
  END IF;
  SELECT sum(quantity) INTO net FROM procurement.goods_movement_item
  WHERE tenant_id = NEW.tenant_id AND receipt_movement_id = NEW.receipt_movement_id AND receipt_item_no = NEW.receipt_item_no;
  IF net > 0 OR -net > r.quantity THEN
    RAISE EXCEPTION 'the returns of a goods receipt item take back between nothing and what it received'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'goods_movement_item_returned_receipt';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION procurement.check_returned_receipt() OWNER TO erp_owner;
CREATE TRIGGER goods_movement_item_returned_receipt AFTER INSERT ON procurement.goods_movement_item
  FOR EACH ROW EXECUTE FUNCTION procurement.check_returned_receipt();
