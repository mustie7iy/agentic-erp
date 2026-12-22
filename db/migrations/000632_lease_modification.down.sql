-- The revert is refused while a lease contract was modified or reassessed,
-- or a company names a lease modification account: the previous version
-- reads every schedule line and payment of a contract, the superseded
-- versions with the current, and cannot hold the accounts (06 §6.4: a down
-- migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM leases.modification) OR EXISTS (SELECT FROM leases.contract WHERE schedule_version > 1)
     OR EXISTS (SELECT FROM ledger.account_determination WHERE key IN ('lease_modification_gain', 'lease_modification_loss'))
     OR EXISTS (SELECT FROM ledger.account_determination_removal WHERE key IN ('lease_modification_gain', 'lease_modification_loss')) THEN
    RAISE EXCEPTION 'lease contracts were modified or a company names a lease modification account: reverting would read superseded schedules as current'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'leases.contract.modify' OR permission_b = 'leases.contract.modify';
DELETE FROM identity.role_permission WHERE permission_code = 'leases.contract.modify';
DELETE FROM ref.permission WHERE code = 'leases.contract.modify';
REVOKE UPDATE (schedule_version) ON leases.contract FROM erp_app;

-- 000580's and 000332's functions.
CREATE OR REPLACE FUNCTION leases.check_contract_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  movable CONSTANT text[] := ARRAY['lessor_id', 'cost_center_id', 'version', 'updated_by', 'updated_at'];
BEGIN
  IF OLD.status <> 'draft' AND to_jsonb(NEW) - movable IS DISTINCT FROM to_jsonb(OLD) - movable THEN
    RAISE EXCEPTION 'lease contract %: only a draft changes, an active one its lessor and cost center alone (lease_contract_fixed_once_active)', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_contract_fixed_once_active';
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION leases.check_payment_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  k record;
BEGIN
  SELECT status, payments_revision INTO k FROM leases.contract WHERE tenant_id = NEW.tenant_id AND id = NEW.contract_id;
  IF FOUND AND (k.status <> 'draft' OR k.payments_revision <> NEW.revision) THEN
    RAISE EXCEPTION 'lease contract %: payments are written for a draft''s current revision alone (lease_payment_of_current_draft)', NEW.contract_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_payment_of_current_draft';
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION leases.check_run_posting() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('leases.run:' || NEW.tenant_id::text || ':' || k.legal_entity_id::text, 0))
    FROM leases.contract k WHERE k.tenant_id = NEW.tenant_id AND k.id = NEW.contract_id;
  IF EXISTS (SELECT FROM leases.run_posting p WHERE p.tenant_id = NEW.tenant_id AND p.contract_id = NEW.contract_id
      AND p.last_line_no >= NEW.first_line_no) THEN
    RAISE EXCEPTION 'lease run posting of contract % from line %: a line is posted once (lease_line_posted_once)', NEW.contract_id, NEW.first_line_no
      USING ERRCODE = 'check_violation', CONSTRAINT = 'lease_line_posted_once';
  END IF;
  RETURN NEW;
END $$;

DROP TABLE leases.modification;
DROP TRIGGER lease_schedule_of_current_version ON leases.schedule_line;
DROP FUNCTION leases.check_current_schedule_version();
ALTER TABLE leases.run_posting DROP CONSTRAINT run_posting_first_line_fkey, DROP CONSTRAINT run_posting_last_line_fkey;
ALTER TABLE leases.schedule_line DROP CONSTRAINT schedule_line_pkey,
  ADD CONSTRAINT schedule_line_pkey PRIMARY KEY (tenant_id, contract_id, line_no);
ALTER TABLE leases.run_posting
  ADD CONSTRAINT run_posting_first_line_fkey FOREIGN KEY (tenant_id, contract_id, first_line_no) REFERENCES leases.schedule_line (tenant_id, contract_id, line_no),
  ADD CONSTRAINT run_posting_last_line_fkey FOREIGN KEY (tenant_id, contract_id, last_line_no) REFERENCES leases.schedule_line (tenant_id, contract_id, line_no);
ALTER TABLE leases.run_posting DROP COLUMN schedule_version;
ALTER TABLE leases.schedule_line DROP COLUMN schedule_version;
ALTER TABLE leases.contract DROP COLUMN schedule_version;

-- 000562's check, NOT VALID as it added it (000563 validated it).
ALTER TABLE ledger.account_determination DROP CONSTRAINT account_determination_key_check;
ALTER TABLE ledger.account_determination ADD CONSTRAINT account_determination_key_check
  CHECK (key IN ('ap_reconciliation', 'ar_reconciliation', 'input_tax', 'output_tax', 'bank', 'gr_ir', 'price_difference',
                 'cash_discount', 'fx_gain', 'fx_loss', 'rounding', 'down_payment', 'retained_earnings', 'contract_asset',
                 'contract_liability', 'right_of_use_asset', 'lease_liability', 'lease_interest', 'right_of_use_depreciation',
                 'right_of_use_accumulated_depreciation', 'payment_difference_expense', 'payment_difference_revenue',
                 'cash_discount_granted', 'supplier_rebate', 'customer_down_payment')
         OR key ~ '^inventory_(stock|receipt|initial_entry|consumption|scrapping|price_difference|revaluation|difference|cost_of_goods_sold):[0-9A-Z]{1,4}$') NOT VALID;
