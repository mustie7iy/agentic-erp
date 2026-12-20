-- Profitability segments on journal lines (V158; ADR-0075 As built V158;
-- 03-data-model §3.7): a segment is a combination of the characteristics
-- margin analysis reports by, a customer and an item key (the key of a
-- sales order item, ADR-0075 §6), as SAP's margin analysis keeps a
-- profitability segment number per combination (from memory). The ledger
-- writes one row per combination the first time a posting derives it and
-- never changes it, so a line's segment is what it was posted with.
-- The customer is the partner context's business partner, held by id
-- without a foreign key (02 §2.1), as journal_line.partner_id is; the
-- ledger checks a customer entered on a manual line before it posts.
CREATE TABLE ledger.profitability_segment (
  tenant_id   uuid NOT NULL,
  id          uuid NOT NULL,
  customer_id uuid,
  item_key    text CONSTRAINT profitability_segment_item_key_check CHECK (btrim(item_key) <> '' AND length(item_key) <= 40),
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  -- A segment names at least one characteristic: a line with none
  -- carries no segment.
  CONSTRAINT profitability_segment_characteristic CHECK (customer_id IS NOT NULL OR item_key IS NOT NULL)
);
-- One row per combination, a missing characteristic included (the nil
-- uuid is no customer and the empty text no key, item_key_check): postings
-- deriving the same combination at once meet on this key and take the one
-- row (the ledger inserts ON CONFLICT DO NOTHING, in key order), and a
-- posting finds its combinations' rows through it by the same expressions.
CREATE UNIQUE INDEX profitability_segment_values ON ledger.profitability_segment
  (tenant_id, coalesce(customer_id, '00000000-0000-0000-0000-000000000000'), coalesce(item_key, ''));
CREATE TRIGGER profitability_segment_kept BEFORE UPDATE OR DELETE ON ledger.profitability_segment
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('ledger.profitability_segment'::regclass);

-- Which accounts' lines carry a segment: the configuration's
-- controlling.profitability_segments, applied to the chart's accounts on
-- activation as their cost element is. A constant default rewrites no row.
ALTER TABLE ledger.gl_account ADD COLUMN profitability_segment boolean NOT NULL DEFAULT false;

-- The line's segment. Expand only (06 §6.4): a nullable column without a
-- default rewrites no partition, and the foreign key is added NOT VALID to
-- each partition, which reads none of its rows (PostgreSQL 17 cannot add a
-- NOT VALID foreign key to a partitioned table); 000591 validates them and
-- adds the parent's. Lines posted before keep NULL: nothing is backfilled.
ALTER TABLE ledger.journal_line ADD COLUMN profitability_segment_id uuid;
DO $$
DECLARE p regclass;
BEGIN
  FOR p IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = 'ledger.journal_line'::regclass ORDER BY 1 LOOP
    EXECUTE format('ALTER TABLE %s ADD CONSTRAINT journal_line_profitability_segment_fkey FOREIGN KEY (tenant_id, profitability_segment_id)
      REFERENCES ledger.profitability_segment (tenant_id, id) NOT VALID', p);
  END LOOP;
END $$;
