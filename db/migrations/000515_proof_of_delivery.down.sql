-- Proofs of delivery, which the previous version cannot hold, are refused
-- rather than dropped (06 §6.4: a down migration loses no data). The
-- guard reads every tenant's rows.
SET LOCAL row_security = off; -- a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM shipping.outbound_delivery_proof) THEN
    RAISE EXCEPTION 'proofs of delivery of outbound deliveries exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TRIGGER outbound_delivery_partial_issue_proof_kept ON shipping.outbound_delivery_partial_issue;
DROP TRIGGER outbound_delivery_proof_kept ON shipping.outbound_delivery;
DROP FUNCTION shipping.outbound_delivery_proof_kept();
DROP TABLE shipping.outbound_delivery_proof_item;
DROP TABLE shipping.outbound_delivery_proof;
DROP FUNCTION shipping.outbound_delivery_proof_issued();
ALTER TABLE shipping.outbound_delivery DROP CONSTRAINT outbound_delivery_customer_once;
