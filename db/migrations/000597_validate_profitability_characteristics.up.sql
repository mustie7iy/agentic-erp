-- Validates the checks 000596 added NOT VALID (V159; 06 §6.4): a scan
-- under SHARE UPDATE EXCLUSIVE, which leaves postings running.
ALTER TABLE ledger.profitability_segment VALIDATE CONSTRAINT profitability_segment_region_check;
ALTER TABLE ledger.profitability_segment VALIDATE CONSTRAINT profitability_segment_product_group_check;
ALTER TABLE ledger.profitability_segment VALIDATE CONSTRAINT profitability_segment_characteristics;
