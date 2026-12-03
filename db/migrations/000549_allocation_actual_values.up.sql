-- Receiver shares from actual values (T60s; ADR-0064 As built T60s,
-- plan-depth-3 §T60s). A cycle's receivers may share by their actual
-- values of the period run on accounts the cycle names: the share basis
-- actual_values, with the accounts (the ledger's, no foreign key crosses
-- a schema; the controlling context checks them through
-- ledger.AssignmentBalances when the cycle is defined). Expand only (06
-- §6.4): a nullable column, a trigger about a value the previous version
-- never writes, and wider checks added NOT VALID, which 000550
-- validates. The previous version reads a cycle by actual values as one
-- by a basis it does not know: its reads of such a cycle fail until the
-- update completes, and it writes none.

-- The share basis actual_values, with 1 to 20 accounts exactly on it.
-- That an account is named once, and of the company, is the
-- application's check: an array holds no foreign key.
ALTER TABLE controlling.allocation_cycle DROP CONSTRAINT allocation_cycle_share_basis;
ALTER TABLE controlling.allocation_cycle ADD CONSTRAINT allocation_cycle_share_basis
  CHECK (share_basis IN ('fixed_percentages', 'statistical_key_figure', 'fixed_amounts', 'actual_values')) NOT VALID;
ALTER TABLE controlling.allocation_cycle ADD COLUMN basis_account_ids uuid[];     -- ledger context
ALTER TABLE controlling.allocation_cycle ADD CONSTRAINT allocation_cycle_basis_accounts
  CHECK ((share_basis = 'actual_values') = (basis_account_ids IS NOT NULL)
    AND (basis_account_ids IS NULL OR (cardinality(basis_account_ids) BETWEEN 1 AND 20 AND array_position(basis_account_ids, NULL) IS NULL))) NOT VALID;

-- A cycle keeps its basis accounts too (000385's function with them).
CREATE OR REPLACE FUNCTION controlling.check_allocation_cycle() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF (NEW.legal_entity_id, NEW.code, NEW.kind, NEW.sender_cost_center_id, NEW.assessment_account_id, NEW.share_basis, NEW.statistical_key_figure_id,
      NEW.basis_account_ids)
      IS DISTINCT FROM (OLD.legal_entity_id, OLD.code, OLD.kind, OLD.sender_cost_center_id, OLD.assessment_account_id, OLD.share_basis,
        OLD.statistical_key_figure_id, OLD.basis_account_ids) THEN
    RAISE EXCEPTION 'allocation cycle % keeps its company, code, kind, sender, assessment account, share basis, key figure and basis accounts', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_cycle_identity_kept';
  END IF;
  RETURN NEW;
END $$;
