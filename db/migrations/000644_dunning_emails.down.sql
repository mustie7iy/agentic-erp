-- Dunning addresses and e-mails the previous version cannot hold are
-- refused rather than dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM collections.dunning_email) OR EXISTS (SELECT FROM collections.dunning_recipient) THEN
    RAISE EXCEPTION 'dunning e-mails or addresses exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE collections.dunning_email;
DROP FUNCTION collections.dunning_email_kept();
DROP TABLE collections.dunning_recipient;
REVOKE USAGE ON SCHEMA collections FROM erp_worker;
