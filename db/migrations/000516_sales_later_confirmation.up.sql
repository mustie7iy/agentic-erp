-- Confirmation on a later date than asked for (S2j3; ADR-0082 As built
-- S2j3; 03-data-model §3.16): where its company's configuration says so
-- (companies[].availability.later_confirmation), the availability check
-- confirms an item its plant's stock does not cover on the requested
-- delivery date in two schedule lines: what the stock covers on that date
-- and the rest on the day the material's replenishment lead time ends,
-- later than asked for. The rest is the item's part on the lead time
-- (lead_time_quantity, lead_time_date, 000493); lead_time_later marks
-- that it is confirmed for that later day, so its outbound deliveries
-- take it only from then. Set only beside a part on the lead time.
-- Expand only (06 §6.4): a column defaulting to false on every existing
-- item, which the previous version neither reads nor writes (a constant
-- default rewrites no rows). The setting is off by default; a company
-- that turns it on during the rollout may meet one refusal of a previous
-- server: a change that clears, on an item confirmed later, its part on
-- the lead time meets sales_order_item_lead_time_later (a 500 there).
ALTER TABLE sales.sales_order_item
  ADD COLUMN lead_time_later boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT sales_order_item_lead_time_later CHECK (NOT lead_time_later OR lead_time_quantity IS NOT NULL);
GRANT UPDATE (lead_time_later) ON sales.sales_order_item TO erp_app;
