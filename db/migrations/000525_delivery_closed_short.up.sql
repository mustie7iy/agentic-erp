-- An outbound delivery closed short (S2b6; ADR-0083 As built S2b6;
-- 03-data-model §3.36). A delivery its partial goods issues (S2b5) issued
-- in part, with nothing picked left to issue, is closed at what they
-- issued: it ends closed_short on the company's date, and what it still
-- held goes back to the order, as its goods issue gives back what is not
-- picked (sales.delivery_assignment, negated). Its customer's receipt is
-- then confirmed as a goods-issued delivery's is (S2a2), received on or
-- after its last partial goods issue's day not reversed. Expand only (06 §6.4): a
-- nullable column the previous version neither reads nor writes, checks
-- widened or added NOT VALID (validated by 000526), and the proof's rule
-- widened to a status the previous version never writes.

-- A delivery closed short names its day; one in any other status, none.
-- Once closed it changes no more but for its shipment and a partial goods
-- issue's reversal, which moves its version alone (000508's
-- outbound_delivery_open: it is no longer created), and its items no more
-- (000409's outbound_delivery_item_open), and it takes no partial goods
-- issue (000508's outbound_delivery_partial_issue_picked).
ALTER TABLE shipping.outbound_delivery
  ADD COLUMN closed_short_date date,
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed', 'closed_short')) NOT VALID,
  ADD CONSTRAINT outbound_delivery_closed_short CHECK ((status = 'closed_short') = (closed_short_date IS NOT NULL)) NOT VALID;
GRANT UPDATE (closed_short_date) ON shipping.outbound_delivery TO erp_app;

-- 000515's rule, widened: a proof is of a delivery whose goods issue is
-- posted and not reversed, received on or after the goods issue's day, or
-- of one closed short, received on or after its last partial goods
-- issue's day not reversed (the goods of a reversed one came back; with
-- every one reversed, nothing issued is received).
CREATE OR REPLACE FUNCTION shipping.outbound_delivery_proof_issued() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM shipping.outbound_delivery d
      WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.outbound_delivery_id
        AND ((d.status = 'goods_issued' AND NEW.received_date >= d.goods_issue_date)
          OR (d.status = 'closed_short' AND NEW.received_date >= (SELECT max(p.goods_issue_date) FROM shipping.outbound_delivery_partial_issue p
            WHERE p.tenant_id = d.tenant_id AND p.outbound_delivery_id = d.id AND p.reversal_date IS NULL)))) THEN
    RAISE EXCEPTION 'outbound delivery %: a proof of delivery is of a goods-issued delivery, received on or after its goods issue''s day', NEW.outbound_delivery_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_proof_issued';
  END IF;
  RETURN NULL;
END $$;
