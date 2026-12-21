-- migrate:no-transaction
-- The two-characteristic key gives way to 000607's (V159), which a second
-- region, sales organization or product group of the same customer and
-- key needs. A V158 server still running beside this version meets a new
-- combination on 000607's index all the same (its insert names no
-- conflict target), but reads one by its customer and key alone, so it
-- may give a line a segment that also names a further characteristic:
-- V158 and V159 are released together (lanes profseg and margin), and
-- V158 is not to run beside this migration.
DROP INDEX CONCURRENTLY IF EXISTS ledger.profitability_segment_values;
