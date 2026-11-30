-- A purchase order item's under-delivery tolerance in percent (S1e3,
-- ADR-0082 As built S1e3): received to within it of its ordered quantity,
-- the item counts as delivered completely, so it has nothing open (read
-- on the order, never stored). The over-delivery tolerance beside it
-- (000006) still bounds what is received. 0 for every item there is: a
-- delivery is complete once the ordered quantity is received, as before.
ALTER TABLE procurement.purchase_order_item
  ADD COLUMN under_delivery_pct numeric(9,6) NOT NULL DEFAULT 0
    CONSTRAINT purchase_order_item_under_delivery_pct_check CHECK (under_delivery_pct BETWEEN 0 AND 100);
