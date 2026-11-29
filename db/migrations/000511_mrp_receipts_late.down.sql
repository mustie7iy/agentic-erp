-- The receipts a run line reports due late, which the previous version
-- cannot hold, are refused rather than dropped (06 §6.4: a down
-- migration loses no data); with none, the down drops what 000511 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM mrp.run_line WHERE receipts_late IS NOT NULL) THEN
    RAISE EXCEPTION 'run lines report receipts due late; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
ALTER TABLE mrp.run_line DROP COLUMN receipts_late;
