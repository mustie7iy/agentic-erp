-- Reverses 000597. A down migration loses no data (06 §6.4): the revert
-- is refused while an order keeps the number it had in SAP
-- (sales_order_source_numbers_kept), which would go with the column.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.sales_order WHERE source_document_number IS NOT NULL) THEN
    RAISE EXCEPTION 'sales orders keep the numbers they had in SAP: reverting 000597 would lose them (sales_order_source_numbers_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_order_source_numbers_kept';
  END IF;
END $$;
DROP INDEX sales.sales_order_one_per_source_document;
ALTER TABLE sales.sales_order DROP COLUMN source_document_number;
