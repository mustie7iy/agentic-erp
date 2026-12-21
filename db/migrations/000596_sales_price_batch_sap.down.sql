-- Reverses 000596. A down migration loses no data (06 §6.4): the revert
-- is refused while a batch taken over from SAP is recorded
-- (sap_price_batches_kept), which the narrower CHECK would not hold.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.price_batch WHERE origin = 'sap') THEN
    RAISE EXCEPTION 'price batches taken over from SAP are recorded: reverting 000596 would lose them (sap_price_batches_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sap_price_batches_kept';
  END IF;
END $$;
ALTER TABLE sales.price_batch
  DROP CONSTRAINT price_batch_origin_check,
  ADD CONSTRAINT price_batch_origin_check CHECK (origin IN ('change', 'upload'));
