-- 000642's rules, validated apart so their scans take no lock that blocks
-- writes (06 §6.4).
ALTER TABLE sales.quotation_item VALIDATE CONSTRAINT quotation_item_billing_basis;
ALTER TABLE sales.sales_order_item VALIDATE CONSTRAINT sales_order_item_billing_basis;
ALTER TABLE sales.sales_order_item VALIDATE CONSTRAINT sales_order_item_quantities;
