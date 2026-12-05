-- A customer invoice item's goods under the UAE domestic reverse charge
-- (A004; ADR-0061 As built A004, ADR-0049 As built A004): its type of goods
-- (goods_type, PINT AE's BTAE-09 from the AE-GoodsType list, IBR-166-AE,
-- IBR-006-AE) and its item's GTIN (gtin, IBT-157 of scheme 0160,
-- IBR-174-AE), which the e-invoice of a reverse-charge (AE) line states.
-- Both or neither, and only on an item under a tax code charging no tax:
-- that the code is a reverse-charge supply code, and the goods type one of
-- the list, are the context's checks (receivables.reverse_charge_goods_type,
-- receivables.not_reverse_charge); the GTIN is 8, 12, 13 or 14 digits, its
-- check digit the context's (internal/platform/gtin). Expand only: nullable
-- columns, null on every existing item, which the previous version neither
-- reads nor writes (06 §6.4).
ALTER TABLE receivables.customer_invoice_item ADD COLUMN goods_type text, ADD COLUMN gtin text;
ALTER TABLE receivables.customer_invoice_item
  ADD CONSTRAINT customer_invoice_item_reverse_charge
    CHECK ((goods_type IS NULL AND gtin IS NULL) OR (goods_type IS NOT NULL AND gtin IS NOT NULL AND tax_code IS NOT NULL AND tax_amount = 0)),
  ADD CONSTRAINT customer_invoice_item_goods_type CHECK (goods_type ~ '^DL8\.48\.[0-9]{1,2}\.[0-9]{1,2}$'),
  ADD CONSTRAINT customer_invoice_item_gtin CHECK (gtin ~ '^([0-9]{8}|[0-9]{12,14})$');
