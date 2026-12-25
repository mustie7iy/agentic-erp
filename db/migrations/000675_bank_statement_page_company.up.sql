-- migrate:no-transaction
-- A company's page of bank statements without the house bank
-- (ListBankStatements, ADR-0045 As built keyset): the list orders by
-- closing date then id, in one direction, and bank_statement_by_date leads
-- with the house bank, so a page read and sorted every statement of the
-- company (TestListReadsOnlyItsPageInASharedTable). Walked forwards or
-- backwards, this index reads the page. Built concurrently (06 §6.4); a
-- failed build leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY bank_statement_page_company ON payments.bank_statement (tenant_id, legal_entity_id, closing_date, id);
