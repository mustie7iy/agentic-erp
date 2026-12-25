-- migrate:no-transaction
-- A company's page of supplier invoices by invoice date (ListSupplierInvoices,
-- ADR-0045 As built keyset): the list orders by invoice date then id, in
-- one direction, and no index served it (supplier_invoice_by_status needs
-- the status, supplier_invoice_without_order holds only invoices without an
-- order), so a page read and sorted every invoice of the company
-- (TestListReadsOnlyItsPageInASharedTable). Walked forwards or backwards,
-- this index reads the page. Built concurrently (06 §6.4); a failed build
-- leaves an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY supplier_invoice_page_date ON payables.supplier_invoice (tenant_id, legal_entity_id, invoice_date, id);
