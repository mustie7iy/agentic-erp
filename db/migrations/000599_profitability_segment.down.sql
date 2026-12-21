-- A segment is what posted lines were posted with, which the previous
-- version cannot hold: the revert is refused while one exists rather than
-- dropping it (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM ledger.profitability_segment) THEN
    RAISE EXCEPTION 'profitability segments exist: 000599 cannot be reverted' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- Dropping the column drops each partition's foreign key with it.
ALTER TABLE ledger.journal_line DROP COLUMN profitability_segment_id;
ALTER TABLE ledger.gl_account DROP COLUMN profitability_segment;
DROP TABLE ledger.profitability_segment;
