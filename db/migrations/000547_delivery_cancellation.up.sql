-- An outbound delivery cancelled (S2b7; ADR-0083 As built S2b7;
-- 03-data-model §3.36). A delivery of which nothing stands issued (no
-- goods issue, every partial goods issue reversed) is cancelled with a
-- reason: it ends cancelled on the company's date, kept (never deleted),
-- and what it held goes back to the order (sales.delivery_assignment,
-- negated), as closing short (S2b6) gives back what is not issued.
-- Nothing is posted. Expand only (06 §6.4): nullable columns the previous
-- version neither reads nor writes, checks widened or added NOT VALID
-- (validated by 000548), and a trigger on a status the previous version
-- never writes.

-- A cancelled delivery names its day and its reason; one in any other
-- status, neither. Once cancelled it changes no more but for its shipment
-- (000508's outbound_delivery_open: it is no longer created), and its
-- items no more (000409's outbound_delivery_item_open), and it takes no
-- partial goods issue (000508's outbound_delivery_partial_issue_open) or
-- proof of delivery (000528's outbound_delivery_proof_issued).
-- 000508's outbound_delivery_issued_fixed refuses a cancelled delivery's
-- change with the words "its goods issue is posted": an applied
-- migration's message is not changed, and the application refuses first
-- (409 shipping.cancelled), so only a direct write reads those words.
ALTER TABLE shipping.outbound_delivery
  ADD COLUMN cancelled_date date,
  ADD COLUMN cancellation_reason text,
  ADD CONSTRAINT outbound_delivery_cancellation_reason_check CHECK (btrim(cancellation_reason) <> '' AND length(cancellation_reason) <= 2000) NOT VALID,
  DROP CONSTRAINT outbound_delivery_status_check,
  ADD CONSTRAINT outbound_delivery_status_check CHECK (status IN ('created', 'goods_issued', 'goods_issue_reversed', 'closed_short', 'cancelled')) NOT VALID,
  ADD CONSTRAINT outbound_delivery_cancelled CHECK ((status = 'cancelled') = (cancelled_date IS NOT NULL)
    AND (status = 'cancelled') = (cancellation_reason IS NOT NULL)) NOT VALID;
GRANT UPDATE (cancelled_date, cancellation_reason) ON shipping.outbound_delivery TO erp_app;

-- A delivery is cancelled only while nothing of it stands issued: a
-- partial goods issue not reversed refuses it (the application refuses
-- it first, 409 shipping.partly_issued). Neither this trigger nor 000508's
-- outbound_delivery_partial_issue_open locks what it reads: the rule
-- holds against concurrent writers because every application path that
-- changes a delivery or its partial goods issues takes the delivery's row
-- lock first (ADR-0008).
CREATE FUNCTION shipping.outbound_delivery_cancelled_unissued() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_partial_issue p
      WHERE p.tenant_id = NEW.tenant_id AND p.outbound_delivery_id = NEW.id AND p.reversal_date IS NULL) THEN
    RAISE EXCEPTION 'outbound delivery %: a partial goods issue of it is not reversed, so it is not cancelled', NEW.number
      USING ERRCODE = 'check_violation', CONSTRAINT = 'outbound_delivery_cancelled_unissued';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION shipping.outbound_delivery_cancelled_unissued() OWNER TO erp_owner;
CREATE TRIGGER outbound_delivery_cancelled_unissued BEFORE UPDATE OF status ON shipping.outbound_delivery
  FOR EACH ROW WHEN (NEW.status = 'cancelled' AND OLD.status IS DISTINCT FROM 'cancelled')
  EXECUTE FUNCTION shipping.outbound_delivery_cancelled_unissued();
