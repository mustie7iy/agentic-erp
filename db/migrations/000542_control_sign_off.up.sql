-- A control signed off by its owner for a period (T98d; ADR-0078 §14;
-- 03-data-model §3.31): the owner's conclusion on whether the control
-- worked in a month, a quarter or a year, with a comment. One sign-off
-- stands per control and period; it is replaced only by withdrawing it
-- with a reason, and the withdrawn one is kept. signed_by and
-- withdrawn_by are the identity context's: no foreign key leaves the
-- schema (02 §2.1). Expand only: a new function and a new table, which
-- the previous version neither reads nor writes (06 §6.4).

-- The period a control is signed off for, by how often it is performed
-- (ADR-0078 §14): a month for a control performed continuously, daily,
-- weekly or monthly, a quarter for a quarterly one, a year for a yearly
-- or ad hoc one. The library reads it on every control, and a sign-off
-- is checked against it, so it is written once, here.
CREATE FUNCTION grc.sign_off_period_kind(frequency text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE frequency WHEN 'quarterly' THEN 'quarter' WHEN 'yearly' THEN 'year' WHEN 'ad_hoc' THEN 'year' ELSE 'month' END
$$;
ALTER FUNCTION grc.sign_off_period_kind(text) OWNER TO erp_owner;

-- A sign-off (ADR-0078 §14): the period by its kind and first day, the
-- owner's conclusion and comment, who signed and when; withdrawn once,
-- with a reason, by whom and when.
CREATE TABLE grc.control_sign_off (
  tenant_id          uuid NOT NULL,
  id                 uuid NOT NULL,
  control_id         uuid NOT NULL,
  period_kind        text NOT NULL CONSTRAINT control_sign_off_period_kind_check CHECK (period_kind IN ('month', 'quarter', 'year')),
  period_start       date NOT NULL,
  conclusion         text NOT NULL CONSTRAINT control_sign_off_conclusion_check
                       CHECK (conclusion IN ('effective', 'effective_with_exceptions', 'not_effective')),
  comment            text NOT NULL CONSTRAINT control_sign_off_comment_check CHECK (length(btrim(comment)) > 0 AND length(comment) <= 2000),
  status             text NOT NULL DEFAULT 'signed' CONSTRAINT control_sign_off_status_check CHECK (status IN ('signed', 'withdrawn')),
  withdrawal_reason  text CONSTRAINT control_sign_off_withdrawal_reason_check
                       CHECK (length(btrim(withdrawal_reason)) > 0 AND length(withdrawal_reason) <= 1000),
  withdrawn_at       timestamptz,
  withdrawn_by       uuid,             -- identity context: the person who withdrew it
  version            integer NOT NULL DEFAULT 1 CONSTRAINT control_sign_off_version_check CHECK (version >= 1),
  signed_by          uuid NOT NULL,    -- identity context: the control's owner who signed
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  updated_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT control_sign_off_control_fkey FOREIGN KEY (tenant_id, control_id) REFERENCES grc.control (tenant_id, id),
  -- A period starts on its kind's first day: the 1st of a month, of a
  -- quarter's first month, or 1 January.
  CONSTRAINT control_sign_off_period_check CHECK (period_start = date_trunc(period_kind, period_start::timestamp)::date),
  -- A withdrawn sign-off says why, when and by whom; a standing one none
  -- of these.
  CONSTRAINT control_sign_off_withdrawn_check CHECK ((status = 'withdrawn') = (withdrawal_reason IS NOT NULL)
    AND (withdrawal_reason IS NULL) = (withdrawn_at IS NULL) AND (withdrawal_reason IS NULL) = (withdrawn_by IS NULL))
);
CREATE TRIGGER control_sign_off_touch BEFORE UPDATE ON grc.control_sign_off FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- One sign-off stands per control and period; a withdrawn one frees it.
CREATE UNIQUE INDEX control_sign_off_once ON grc.control_sign_off (tenant_id, control_id, period_kind, period_start) WHERE status = 'signed';
-- A control's sign-offs, the latest period first, as they are listed and
-- as the library reads the latest.
CREATE INDEX control_sign_off_latest ON grc.control_sign_off (tenant_id, control_id, period_start DESC, id DESC);
SELECT platform.secure_table('grc.control_sign_off'::regclass);

-- A withdrawn sign-off is fixed: withdrawing is its last change.
CREATE FUNCTION grc.check_control_sign_off_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'withdrawn' THEN
    RAISE EXCEPTION 'control sign-off %: a withdrawn sign-off is not changed (control_sign_off_withdrawn_fixed)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'control_sign_off_withdrawn_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION grc.check_control_sign_off_change() OWNER TO erp_owner;
CREATE TRIGGER control_sign_off_withdrawn_fixed BEFORE UPDATE ON grc.control_sign_off
  FOR EACH ROW EXECUTE FUNCTION grc.check_control_sign_off_change();
-- Withdrawing is the only change: what was signed stays, and no sign-off
-- is deleted.
REVOKE UPDATE ON grc.control_sign_off FROM erp_app;
GRANT UPDATE (status, withdrawal_reason, withdrawn_at, withdrawn_by, version, updated_by) ON grc.control_sign_off TO erp_app;
