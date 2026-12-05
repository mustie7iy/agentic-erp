-- Partners' legal registrations, which the previous version cannot hold,
-- are refused rather than dropped (06 §6.4: a down migration loses no
-- data). With none, the down drops what 000575 added.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM partner.legal_registration) THEN
    RAISE EXCEPTION 'business partners'' legal registrations exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE partner.legal_registration;
