-- A lease contract corrected after entry (V092; ADR-0073 §10; 03-data-model
-- §3.33). A draft takes any of its terms again: its payments are written
-- again from the corrected terms as a new revision, the earlier ones kept,
-- superseded, and read no more, since no row of the context is deleted. An
-- active contract takes only what changes no figure, its lessor and its
-- cost center. Expand only (06 §6.4): two columns with a default of 1, the
-- revision every existing row is, the payments' keys widened by it, column
-- grants and a looser rule for an active contract, which the previous
-- version neither reads nor writes.

-- The revision of the payments a contract reads: 1 when it is created,
-- one more each time a correction of a draft writes its payments again.
ALTER TABLE leases.contract
  ADD COLUMN payments_revision integer NOT NULL DEFAULT 1 CONSTRAINT contract_payments_revision_check CHECK (payments_revision >= 1);

-- Each payment belongs to a revision of its contract's payments: numbered
-- and dated once within it, and written while it is the contract's
-- current one (lease_payment_of_current_draft), so it is 1 or more.
ALTER TABLE leases.payment ADD COLUMN revision integer NOT NULL DEFAULT 1;
ALTER TABLE leases.payment
  DROP CONSTRAINT payment_date_once,
  DROP CONSTRAINT payment_pkey,
  ADD CONSTRAINT payment_pkey PRIMARY KEY (tenant_id, contract_id, revision, payment_no),
  ADD CONSTRAINT payment_date_once UNIQUE (tenant_id, contract_id, revision, due_date);

-- Payments are written for a draft and its current revision alone: an
-- active contract's schedule was measured from its payments, and a
-- superseded revision is history. A payment of no contract is left to the
-- foreign key.
CREATE FUNCTION leases.check_payment_insert() RETURNS trigger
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
ALTER FUNCTION leases.check_payment_insert() OWNER TO erp_owner;
CREATE TRIGGER lease_payment_of_current_draft BEFORE INSERT ON leases.payment
  FOR EACH ROW EXECUTE FUNCTION leases.check_payment_insert();

-- An active contract changes only its lessor and its cost center, which
-- no posted figure follows from (and its version, who changed it and
-- when); a draft changes as before.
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

GRANT UPDATE (lessor_id, commencement_date, term_months, payment_amount, payment_frequency, payment_timing, annual_rate, cost_center_id, payments_revision)
  ON leases.contract TO erp_app;
