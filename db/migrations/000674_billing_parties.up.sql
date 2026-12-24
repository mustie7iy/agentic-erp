-- A billing document's bill-to party and payer (V251 billing; ADR-0067
-- As built V251 billing; 03-data-model §3.29): the parties its sales
-- order names (V251, migration 000658), the document addressed to the
-- bill-to party and its customer invoice, the open item, posted to the
-- payer. The customer invoice keeps the order's customer as the party
-- the goods were sold to (sold_to_id) when another pays it, so the
-- invoice's tax checks, its e-invoice buyer and its profitability
-- characteristic stay the sold-to party's, as they were.
--
-- Expand and migrate (06 §6.4): nullable columns, which the previous
-- version neither reads nor writes, their rules added NOT VALID and
-- validated by 000675. A billing document without parties stored is
-- addressed to and posted to its customer, as every document was before
-- (the reads take COALESCE). Business partners of the partner context, so
-- no foreign key, as customer_id has none. Insert-only: the column grants
-- of 000296 and 000356 leave them out of UPDATE, as 000265's and 000381's
-- leave sold_to_id.
ALTER TABLE sales.billing_document
  ADD COLUMN bill_to_id uuid,
  ADD COLUMN payer_id   uuid,
  ADD CONSTRAINT billing_document_parties CHECK ((bill_to_id IS NULL) = (payer_id IS NULL)) NOT VALID;
ALTER TABLE receivables.customer_invoice
  ADD COLUMN sold_to_id uuid,
  -- Only an invoice another context enters from its document names a
  -- sold-to party, and only one other than the customer it is posted to.
  ADD CONSTRAINT customer_invoice_sold_to CHECK (sold_to_id IS NULL OR (sold_to_id <> customer_id AND source_document_id IS NOT NULL)) NOT VALID;

-- A billing document stores its order's bill-to party and payer, the
-- customer where the order stores none (an order created before V251),
-- or neither (the previous version's). Checked once, on insert: the
-- parties are never changed, and an order's never either (000658).
CREATE FUNCTION sales.check_billing_document_parties() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.payer_id IS NOT NULL AND NOT EXISTS (SELECT FROM sales.sales_order o
      WHERE o.tenant_id = NEW.tenant_id AND o.id = NEW.sales_order_id
        AND coalesce(o.bill_to_id, o.customer_id) = NEW.bill_to_id AND coalesce(o.payer_id, o.customer_id) = NEW.payer_id) THEN
    RAISE EXCEPTION 'billing document %: its bill-to party and payer are not its sales order''s', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'billing_document_parties_of_order';
  END IF;
  RETURN NULL;
END $$;
CREATE TRIGGER billing_document_parties_of_order AFTER INSERT ON sales.billing_document
  FOR EACH ROW EXECUTE FUNCTION sales.check_billing_document_parties();

-- The documents already stored: one not yet posted is billed as its
-- order says, as one created now is; one posted, or cancelled, keeps the
-- customer it was addressed and posted to (ADR-0067 As built V251,
-- decision 7), its customer invoice's. The touch trigger is held off, so
-- the backfill moves no document's updated_at: nothing a person did
-- changed them; and so is the rule that a document changes only by being
-- posted or cancelled (000356), which the backfill does neither of. The
-- update reads every tenant's rows.
SET LOCAL row_security = off;
ALTER TABLE sales.billing_document DISABLE TRIGGER billing_document_touch, DISABLE TRIGGER billing_document_posted_once;
UPDATE sales.billing_document b
SET bill_to_id = CASE WHEN b.status = 'created' THEN coalesce(o.bill_to_id, b.customer_id) ELSE b.customer_id END,
    payer_id   = CASE WHEN b.status = 'created' THEN coalesce(o.payer_id, b.customer_id) ELSE b.customer_id END
FROM sales.sales_order o
WHERE o.tenant_id = b.tenant_id AND o.id = b.sales_order_id AND b.payer_id IS NULL;
ALTER TABLE sales.billing_document ENABLE TRIGGER billing_document_touch, ENABLE TRIGGER billing_document_posted_once;

-- A customer's credit exposure reads the confirmed orders it pays for in
-- a company (sales.OpenOrders, the payer, or the customer for an order
-- without one), and a payment's lifted blocks the blocked ones.
CREATE INDEX sales_order_by_payer ON sales.sales_order (tenant_id, legal_entity_id, (coalesce(payer_id, customer_id)))
  WHERE status = 'confirmed';
