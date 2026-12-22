-- A customer's return receipt names the delivery it returns (V433;
-- ADR-0083 As built V433; 03-data-model §3.9): an item a return receipt
-- received into stock (it has a cost, return_receipt_item_cost) may name
-- the delivery whose goods issue (601) delivered it, a delivery of the
-- sales order its returns order item bills, delivering that order item,
-- by an outbound delivery's goods issue not reversed; it then goes back at
-- that delivery item's cost rather than at the order item's goods issues'
-- together (SAP's returns delivery with reference to the outbound
-- delivery, from memory). What the receipt items naming a delivery take
-- back of an order item is never more than that delivery delivered of it.
-- Expand only (06 §6.4): a table the previous version neither reads nor
-- writes.
CREATE TABLE sales.return_receipt_item_delivery (
  tenant_id    uuid NOT NULL,
  receipt_id   uuid NOT NULL,
  item_no      integer NOT NULL,
  delivery_id  uuid NOT NULL,
  PRIMARY KEY (tenant_id, receipt_id, item_no),
  CONSTRAINT return_receipt_item_delivery_cost_fkey FOREIGN KEY (tenant_id, receipt_id, item_no)
    REFERENCES sales.return_receipt_item_cost (tenant_id, receipt_id, item_no),
  CONSTRAINT return_receipt_item_delivery_delivery_fkey FOREIGN KEY (tenant_id, delivery_id)
    REFERENCES sales.delivery (tenant_id, id)
);
CREATE INDEX return_receipt_item_delivery_by_delivery ON sales.return_receipt_item_delivery (tenant_id, delivery_id);
CREATE TRIGGER return_receipt_item_delivery_immutable BEFORE UPDATE OR DELETE ON sales.return_receipt_item_delivery
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('sales.return_receipt_item_delivery'::regclass);

-- The delivery named is one a goods issue not reversed made, of the sales
-- order and order item the receipt item's returns order item bills; the
-- receipt items naming it take back of that order item no more than it
-- delivered. The receipts into stock of one sales order wait for one
-- another (sales.return_stock's lock), so the sum reads every one before.
CREATE FUNCTION sales.check_returned_delivery() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE o uuid; n integer; delivered numeric; back numeric;
BEGIN
  SELECT b.sales_order_id, b.order_item_no INTO o, n
  FROM sales.return_receipt_item ci
  JOIN sales.returns_order_item ri ON ri.tenant_id = ci.tenant_id AND ri.returns_order_id = ci.returns_order_id AND ri.item_no = ci.item_no
  JOIN sales.billing_document_item b ON b.tenant_id = ri.tenant_id AND b.billing_document_id = ri.billing_document_id AND b.item_no = ri.billing_item_no
  WHERE ci.tenant_id = NEW.tenant_id AND ci.receipt_id = NEW.receipt_id AND ci.item_no = NEW.item_no;
  SELECT i.quantity INTO delivered
  FROM sales.delivery d JOIN sales.delivery_item i ON i.tenant_id = d.tenant_id AND i.delivery_id = d.id
  WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.delivery_id AND d.sales_order_id = o AND i.order_item_no = n
    AND d.outbound_delivery_id IS NOT NULL
    AND NOT EXISTS (SELECT FROM sales.delivery_reversal x WHERE x.tenant_id = d.tenant_id AND x.delivery_id = d.id);
  IF delivered IS NULL THEN
    RAISE EXCEPTION 'a return receipt item names a goods issue not reversed that delivered its own sales order item'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'return_receipt_item_delivery_returned';
  END IF;
  SELECT sum(ci.quantity) INTO back
  FROM sales.return_receipt_item_delivery k
  JOIN sales.return_receipt_item ci ON ci.tenant_id = k.tenant_id AND ci.receipt_id = k.receipt_id AND ci.item_no = k.item_no
  JOIN sales.returns_order_item ri ON ri.tenant_id = ci.tenant_id AND ri.returns_order_id = ci.returns_order_id AND ri.item_no = ci.item_no
  JOIN sales.billing_document_item b ON b.tenant_id = ri.tenant_id AND b.billing_document_id = ri.billing_document_id AND b.item_no = ri.billing_item_no
  WHERE k.tenant_id = NEW.tenant_id AND k.delivery_id = NEW.delivery_id AND b.order_item_no = n;
  IF back > delivered THEN
    RAISE EXCEPTION 'the return receipts naming a delivery take back no more than it delivered'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'return_receipt_item_delivery_returned';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION sales.check_returned_delivery() OWNER TO erp_owner;
CREATE TRIGGER return_receipt_item_delivery_returned AFTER INSERT ON sales.return_receipt_item_delivery
  FOR EACH ROW EXECUTE FUNCTION sales.check_returned_delivery();
