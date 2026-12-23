-- A sales order's ship-to, bill-to and payer parties (V251; ADR-0067 As
-- built V251): set when the order is created, from the customer's sales
-- data in the company (V230) or as the request names them, and never
-- changed. Business partners of the partner context, so no foreign key,
-- as customer_id has none. An order created before V251 has none stored:
-- each of its parties is its customer, which the reads take
-- (COALESCE). Insert-only: the column grant of 000291 leaves them out of
-- UPDATE.
ALTER TABLE sales.sales_order
  ADD COLUMN ship_to_id uuid,
  ADD COLUMN bill_to_id uuid,
  ADD COLUMN payer_id   uuid,
  ADD CONSTRAINT sales_order_parties_check CHECK ((ship_to_id IS NULL) = (bill_to_id IS NULL) AND (bill_to_id IS NULL) = (payer_id IS NULL));
