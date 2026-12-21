-- Header conditions (V266; ADR-0067 §11, As built V266; 03-data-model
-- §3.29): the rates of the header condition types entered on a quotation
-- or a sales order, a discount off the whole document as a percentage or
-- as an amount in its currency, kept as they were entered, in the
-- procedure's order. Each is applied to the document's items priced from
-- the price records, where it is kept as an item condition: a percentage
-- of each item's value, an amount shared out among the items by their
-- values, so every item's net value, and the tax and revenue on it, stays
-- exact in minor units. A list, empty for a document without one. Expand
-- only (06 §6.4): a column the previous version neither reads nor writes,
-- an empty list on its rows.
ALTER TABLE sales.quotation
  ADD COLUMN header_conditions jsonb NOT NULL DEFAULT '[]'
    CONSTRAINT quotation_header_conditions_list CHECK (jsonb_typeof(header_conditions) = 'array');
ALTER TABLE sales.sales_order
  ADD COLUMN header_conditions jsonb NOT NULL DEFAULT '[]'
    CONSTRAINT sales_order_header_conditions_list CHECK (jsonb_typeof(header_conditions) = 'array');
