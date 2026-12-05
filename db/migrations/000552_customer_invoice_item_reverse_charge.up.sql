-- A004 (ADR-0061 As built A004): the UAE e-invoice of a reverse-charge
-- supply states each item's type of goods (BTAE-09) and GTIN (IBT-157),
-- so the item keeps them. Both or neither, and only on an item charging
-- no tax, so the database alone keeps a taxed item from carrying them;
-- the list and the check digit are the context's (receivables). Expand
-- only: nullable columns the previous version neither reads nor writes.
ALTER TABLE receivables.customer_invoice_item ADD COLUMN goods_type text, ADD COLUMN gtin text;
ALTER TABLE receivables.customer_invoice_item
  ADD CONSTRAINT customer_invoice_item_reverse_charge
    CHECK ((goods_type IS NULL AND gtin IS NULL) OR (goods_type IS NOT NULL AND gtin IS NOT NULL AND tax_code IS NOT NULL AND tax_amount = 0)),
  ADD CONSTRAINT customer_invoice_item_goods_type CHECK (goods_type ~ '^DL8\.48\.[0-9]{1,2}\.[0-9]{1,2}$'),
  ADD CONSTRAINT customer_invoice_item_gtin CHECK (gtin ~ '^([0-9]{8}|[0-9]{12,14})$');
