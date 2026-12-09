-- The revert is refused while a draft's payments were written again: the
-- previous version reads every payment of a contract, the superseded ones
-- with the current. A corrected lessor or cost center stays; the previous
-- version reads them as any other.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM leases.payment WHERE revision > 1) THEN
    RAISE EXCEPTION 'leases.payment holds payments written again by a correction: reverting would read the superseded ones too'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
REVOKE UPDATE (lessor_id, commencement_date, term_months, payment_amount, payment_frequency, payment_timing, annual_rate, cost_center_id, payments_revision)
  ON leases.contract FROM erp_app;
CREATE OR REPLACE FUNCTION leases.check_contract_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status <> 'draft' THEN
    RAISE EXCEPTION 'lease contract %: only a draft changes (lease_contract_fixed_once_active)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_contract_fixed_once_active';
  END IF;
  RETURN NEW;
END $$;
DROP TRIGGER lease_payment_of_current_draft ON leases.payment;
DROP FUNCTION leases.check_payment_insert();
ALTER TABLE leases.payment
  DROP CONSTRAINT payment_date_once,
  DROP CONSTRAINT payment_pkey,
  ADD CONSTRAINT payment_pkey PRIMARY KEY (tenant_id, contract_id, payment_no),
  ADD CONSTRAINT payment_date_once UNIQUE (tenant_id, contract_id, due_date);
ALTER TABLE leases.payment DROP COLUMN revision;
ALTER TABLE leases.contract DROP COLUMN payments_revision;
