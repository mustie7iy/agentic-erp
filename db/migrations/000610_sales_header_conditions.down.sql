-- Reverses 000610. A down migration loses no data (06 §6.4): the revert
-- is refused while a quotation or a sales order holds header conditions
-- (header_conditions_kept), which would go with the columns while their
-- items keep the parts they took.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.quotation WHERE header_conditions <> '[]') OR EXISTS (SELECT FROM sales.sales_order WHERE header_conditions <> '[]') THEN
    RAISE EXCEPTION 'documents hold header conditions: reverting 000610 would lose them (header_conditions_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'header_conditions_kept';
  END IF;
END $$;
ALTER TABLE sales.sales_order DROP COLUMN header_conditions;
ALTER TABLE sales.quotation DROP COLUMN header_conditions;
