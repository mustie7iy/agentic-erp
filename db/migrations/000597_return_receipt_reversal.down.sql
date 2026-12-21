-- Return receipts reversed, which the previous version cannot hold, are
-- refused rather than dropped (06 §6.4: a down migration loses no data):
-- the previous version would count their receipts as received and their
-- 654s would be of a type its checks refuse.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.return_receipt_reversal) OR EXISTS (SELECT FROM inventory.material_document WHERE movement_type = '654') THEN
    RAISE EXCEPTION 'return receipts reversed exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE sales.return_receipt_reversal;
DROP FUNCTION sales.record_return_receipt_reversal();
-- 000596's check of the receipts naming a delivery.
CREATE OR REPLACE FUNCTION sales.check_returned_delivery() RETURNS trigger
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
-- 000591's checks, validated: every row passes them once the 654s are
-- gone.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '553', '554', '555', '556',
                             '311', '312', '301', '302', '601', '602', '643', '653', '701', '702', '321', '322', '343', '344', '349', '350')),
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK (movement_type IN ('321', '322', '343', '344', '349', '350')
      OR (reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '554', '556', '312', '302', '602'))),
  DROP CONSTRAINT material_document_reference,
  ADD CONSTRAINT material_document_reference
    CHECK ((reference IS NOT NULL) = (movement_type IN ('101', '102', '122', '123', '351', '601', '602', '643', '653')));
