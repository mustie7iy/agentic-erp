-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS payments.bank_statement_page_company;
