-- migrate:no-transaction
-- Lookup programme (ADR-0087, As built): the pick list of business
-- partners finds those whose number starts with what was typed. The
-- database's collation is not C, so the key of (tenant_id, number) answers
-- no prefix; this index does (text_pattern_ops), through starts_with, a
-- leakproof comparison row-level security lets an index answer.
-- Built concurrently (06 §6.4); a failed build leaves an invalid index,
-- dropped by hand before the retry.
CREATE INDEX CONCURRENTLY business_partner_number_prefix ON partner.business_partner (tenant_id, number text_pattern_ops);
