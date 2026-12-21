-- A return receipt reversed (V432; ADR-0083 As built V432; 03-data-model
-- §3.9): a person undoes a wrong return receipt, once. Its items of
-- materials kept in stock come out of stock again by a material document
-- of movement type 654 reversing its 653 (SAP's reversal of the return
-- delivery into stock, from memory; the type after it, as 000513's
-- reversal trigger pairs every forward type), referencing the returns
-- order as the 653 does; what the receipt received is no longer received
-- of the returns order's items, which may be received again. Expand only
-- (06 §6.4): a table and a trigger the previous version neither reads nor
-- writes, the material document's checks widened NOT VALID (validated by
-- 000598), which the previous version, writing no 654, always passes.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '553', '554', '555', '556',
                             '311', '312', '301', '302', '601', '602', '643', '653', '654', '701', '702', '321', '322', '343', '344', '349', '350')) NOT VALID,
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK (movement_type IN ('321', '322', '343', '344', '349', '350')
      OR (reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '554', '556', '312', '302', '602', '654'))) NOT VALID,
  DROP CONSTRAINT material_document_reference,
  ADD CONSTRAINT material_document_reference
    CHECK ((reference IS NOT NULL) = (movement_type IN ('101', '102', '122', '123', '351', '601', '602', '643', '653', '654'))) NOT VALID;

CREATE TABLE sales.return_receipt_reversal (
  tenant_id                 uuid NOT NULL,
  receipt_id                uuid NOT NULL,
  returns_order_id          uuid NOT NULL,
  reversal_date             date NOT NULL,
  material_document_id      uuid,  -- inventory context: the 654, of a receipt posted into stock
  material_document_number  text CONSTRAINT return_receipt_reversal_material_document_number_check
                              CHECK (length(material_document_number) BETWEEN 1 AND 40),
  created_at                timestamptz NOT NULL DEFAULT now(),
  created_by                uuid NOT NULL,
  -- A receipt is reversed once.
  PRIMARY KEY (tenant_id, receipt_id),
  CONSTRAINT return_receipt_reversal_receipt_fkey FOREIGN KEY (tenant_id, receipt_id, returns_order_id)
    REFERENCES sales.return_receipt (tenant_id, id, returns_order_id),
  CONSTRAINT return_receipt_reversal_document CHECK ((material_document_id IS NULL) = (material_document_number IS NULL)),
  CONSTRAINT return_receipt_reversal_document_once UNIQUE (tenant_id, material_document_id)
);
CREATE TRIGGER return_receipt_reversal_immutable BEFORE UPDATE OR DELETE ON sales.return_receipt_reversal
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('sales.return_receipt_reversal'::regclass);

-- A reversal takes what its receipt received off the returns order's
-- items and moves the returns order's version, as a receipt adds and
-- moves it (000307); it names a 654 exactly when its receipt was posted
-- into stock, and is dated on or after its receipt.
CREATE FUNCTION sales.record_return_receipt_reversal() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE received date;
BEGIN
  SELECT receipt_date INTO received FROM sales.return_receipt WHERE tenant_id = NEW.tenant_id AND id = NEW.receipt_id;
  IF NEW.reversal_date < received THEN
    RAISE EXCEPTION 'return receipt reversal %: dated before its receipt', NEW.receipt_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'return_receipt_reversal_after_receipt';
  END IF;
  IF (NEW.material_document_id IS NULL) = EXISTS (SELECT FROM sales.return_receipt_posting p WHERE p.tenant_id = NEW.tenant_id
      AND p.receipt_id = NEW.receipt_id) THEN
    RAISE EXCEPTION 'return receipt reversal %: a 654 exactly for a receipt posted into stock', NEW.receipt_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'return_receipt_reversal_posted';
  END IF;
  UPDATE sales.returns_order_item ri SET received_quantity = ri.received_quantity - i.quantity
  FROM sales.return_receipt_item i
  WHERE i.tenant_id = NEW.tenant_id AND i.receipt_id = NEW.receipt_id
    AND ri.tenant_id = i.tenant_id AND ri.returns_order_id = i.returns_order_id AND ri.item_no = i.item_no;
  UPDATE sales.returns_order SET version = version + 1, updated_by = NEW.created_by
  WHERE tenant_id = NEW.tenant_id AND id = NEW.returns_order_id;
  RETURN NULL;
END $$;
ALTER FUNCTION sales.record_return_receipt_reversal() OWNER TO erp_owner;
REVOKE EXECUTE ON FUNCTION sales.record_return_receipt_reversal() FROM PUBLIC;
CREATE TRIGGER return_receipt_reversal_recorded AFTER INSERT ON sales.return_receipt_reversal
  FOR EACH ROW EXECUTE FUNCTION sales.record_return_receipt_reversal();

-- What the receipts naming a delivery take back (V433, 000596) leaves out
-- the receipts reversed since.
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
  WHERE k.tenant_id = NEW.tenant_id AND k.delivery_id = NEW.delivery_id AND b.order_item_no = n
    AND NOT EXISTS (SELECT FROM sales.return_receipt_reversal v WHERE v.tenant_id = k.tenant_id AND v.receipt_id = k.receipt_id);
  IF back > delivered THEN
    RAISE EXCEPTION 'the return receipts naming a delivery take back no more than it delivered'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'return_receipt_item_delivery_returned';
  END IF;
  RETURN NULL;
END $$;
