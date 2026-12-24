-- The item key of a customer invoice item (V158; ADR-0075 As built V158):
-- the key of the sales order item a billing document's item bills, which
-- sales gives the invoice it posts as (and the credit memos of its
-- cancellations and credit memo requests), so that the item's revenue line
-- carries its profitability segment. Checked as a sales item's key is
-- (000290). Expand only: a nullable column without a default; the items
-- entered before keep NULL, and an invoice entered without sales has none.
-- The check is added NOT VALID, reading no row under the ALTER's lock, and
-- validated by 000603 (06 §6.4).
ALTER TABLE receivables.customer_invoice_item ADD COLUMN item_key text,
  ADD CONSTRAINT customer_invoice_item_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40) NOT VALID;
