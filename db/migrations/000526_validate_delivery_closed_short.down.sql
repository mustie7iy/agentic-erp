-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000525's state by adding them back NOT VALID.
ALTER TABLE shipping.outbound_delivery
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed', 'closed_short')) NOT VALID,
  DROP CONSTRAINT outbound_delivery_closed_short,
  ADD CONSTRAINT outbound_delivery_closed_short CHECK ((status = 'closed_short') = (closed_short_date IS NOT NULL)) NOT VALID;
