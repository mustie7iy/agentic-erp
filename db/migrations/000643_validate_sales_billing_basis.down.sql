-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000642's state by adding them back NOT VALID.
ALTER TABLE sales.quotation_item
  DROP CONSTRAINT quotation_item_billing_basis,
  ADD CONSTRAINT quotation_item_billing_basis CHECK (billing_basis IN ('delivery', 'order')) NOT VALID;
ALTER TABLE sales.sales_order_item
  DROP CONSTRAINT sales_order_item_billing_basis,
  ADD CONSTRAINT sales_order_item_billing_basis CHECK (billing_basis IN ('delivery', 'order')) NOT VALID,
  DROP CONSTRAINT sales_order_item_quantities,
  ADD CONSTRAINT sales_order_item_quantities CHECK (billed_quantity >= 0 AND delivered_quantity <= quantity
    AND (billed_quantity <= delivered_quantity OR (billing_basis = 'order' AND billed_quantity <= quantity))) NOT VALID;
