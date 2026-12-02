-- A sign-off, standing or withdrawn, is the record of an owner's
-- conclusion on a control, which the previous version cannot hold, so one
-- is refused rather than dropped (06 §6.4: a down migration loses no
-- data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM grc.control_sign_off) THEN
    RAISE EXCEPTION 'control sign-offs exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE grc.control_sign_off;
DROP FUNCTION grc.check_control_sign_off_change();
DROP FUNCTION grc.sign_off_period_kind(text);
