-- Dropping the parent's foreign key drops the partitions' it took over; a
-- validated key cannot be marked unvalidated again, so the down restores
-- 000590's state by adding each partition's back NOT VALID.
ALTER TABLE ledger.journal_line DROP CONSTRAINT journal_line_profitability_segment_fkey;
DO $$
DECLARE p regclass;
BEGIN
  FOR p IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = 'ledger.journal_line'::regclass ORDER BY 1 LOOP
    EXECUTE format('ALTER TABLE %s ADD CONSTRAINT journal_line_profitability_segment_fkey FOREIGN KEY (tenant_id, profitability_segment_id)
      REFERENCES ledger.profitability_segment (tenant_id, id) NOT VALID', p);
  END LOOP;
END $$;
