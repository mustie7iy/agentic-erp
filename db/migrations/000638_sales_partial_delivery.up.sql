-- Partial delivery rules per customer (V260; ADR-0067 As built V260;
-- 03-data-model §3.29): a customer's sales data in a company holds its
-- partial delivery rule, and each sales order of the customer there takes
-- the rule its sales data had when the order was created, kept as it was:
-- allowed (deliveries as many as it takes, the behaviour before V260)
-- or complete_item (each item delivered in full in one delivery). The
-- sales context refuses a delivery that would break the order's rule;
-- the rule itself is fixed on the order: erp_app is granted no update of
-- it. Expand only
-- (06 §6.4): columns with a default the previous version neither reads
-- nor writes, every existing row allowed, as it was delivered before.
ALTER TABLE sales.customer_sales_data
  ADD COLUMN partial_delivery text NOT NULL DEFAULT 'allowed'
    CONSTRAINT customer_sales_data_partial_delivery_check CHECK (partial_delivery IN ('allowed', 'complete_item'));
GRANT UPDATE (partial_delivery) ON sales.customer_sales_data TO erp_app;

ALTER TABLE sales.sales_order
  ADD COLUMN partial_delivery text NOT NULL DEFAULT 'allowed'
    CONSTRAINT sales_order_partial_delivery_check CHECK (partial_delivery IN ('allowed', 'complete_item'));
