-- Validates the foreign key 000599 added NOT VALID to each journal line
-- partition (06 §6.4), one partition at a time: VALIDATE scans a partition
-- under a lock that lets postings go on. The parent's key is then added:
-- PostgreSQL takes over each partition's validated key of the same
-- definition without scanning it again, and partitions created later get
-- it from the parent.
DO $$
DECLARE p regclass;
BEGIN
  FOR p IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = 'ledger.journal_line'::regclass ORDER BY 1 LOOP
    EXECUTE format('ALTER TABLE %s VALIDATE CONSTRAINT journal_line_profitability_segment_fkey', p);
  END LOOP;
END $$;
-- Adding the parent's key takes a lock that holds up postings: wait at
-- most 10 s for it, and run the migration again later rather than queue
-- every posting behind a long transaction.
SET LOCAL lock_timeout = '10s';
ALTER TABLE ledger.journal_line ADD CONSTRAINT journal_line_profitability_segment_fkey FOREIGN KEY (tenant_id, profitability_segment_id)
  REFERENCES ledger.profitability_segment (tenant_id, id);
