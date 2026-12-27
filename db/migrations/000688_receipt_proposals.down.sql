-- The revert is refused while a receipt proposal exists: the previous
-- version cannot hold them (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM receivables.receipt_proposal) THEN
    RAISE EXCEPTION 'receipt proposals exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE receivables.receipt_proposal_item;
DROP TABLE receivables.receipt_proposal;
DROP FUNCTION receivables.check_receipt_proposal_change();
