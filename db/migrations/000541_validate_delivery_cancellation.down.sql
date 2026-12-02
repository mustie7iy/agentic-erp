-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000540's state by adding them back NOT VALID.
ALTER TABLE shipping.outbound_delivery
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed', 'closed_short', 'cancelled')) NOT VALID,
  DROP CONSTRAINT outbound_delivery_cancelled,
  ADD CONSTRAINT outbound_delivery_cancelled CHECK ((status = 'cancelled') = (cancelled_date IS NOT NULL)
    AND (status = 'cancelled') = (cancellation_reason IS NOT NULL)) NOT VALID,
  DROP CONSTRAINT outbound_delivery_cancellation_reason_check,
  ADD CONSTRAINT outbound_delivery_cancellation_reason_check CHECK (btrim(cancellation_reason) <> '' AND length(cancellation_reason) <= 2000) NOT VALID;
