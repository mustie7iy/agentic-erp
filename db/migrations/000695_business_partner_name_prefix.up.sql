-- migrate:no-transaction
-- Lookup programme (ADR-0087, As built): the pick list of business
-- partners finds those whose name starts with what was typed, whatever
-- the case, on name_norm (capitals, single spaces; 000004). The index of
-- 000004 on name_norm is in the database's collation and answers no
-- prefix; this one does (text_pattern_ops), as 000694 does for numbers.
-- Built concurrently (06 §6.4); a failed build leaves an invalid index,
-- dropped by hand before the retry.
CREATE INDEX CONCURRENTLY business_partner_name_prefix ON partner.business_partner (tenant_id, name_norm text_pattern_ops);
