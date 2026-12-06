-- Cycles by actual values go, with their receivers, their runs and the
-- runs' reversals: a version without them would read such a cycle as one
-- by a basis it does not know. Their entries stay in the journal.
DELETE FROM controlling.allocation_run_reversal v USING controlling.allocation_run r, controlling.allocation_cycle c
  WHERE r.tenant_id = v.tenant_id AND r.id = v.run_id AND c.tenant_id = r.tenant_id AND c.id = r.cycle_id AND c.share_basis = 'actual_values';
DELETE FROM controlling.allocation_run r USING controlling.allocation_cycle c
  WHERE c.tenant_id = r.tenant_id AND c.id = r.cycle_id AND c.share_basis = 'actual_values';
DELETE FROM controlling.allocation_receiver WHERE (tenant_id, cycle_id) IN (SELECT tenant_id, id FROM controlling.allocation_cycle WHERE share_basis = 'actual_values');
DELETE FROM controlling.allocation_cycle WHERE share_basis = 'actual_values';

-- 000385's function.
CREATE OR REPLACE FUNCTION controlling.check_allocation_cycle() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF (NEW.legal_entity_id, NEW.code, NEW.kind, NEW.sender_cost_center_id, NEW.assessment_account_id, NEW.share_basis, NEW.statistical_key_figure_id)
      IS DISTINCT FROM (OLD.legal_entity_id, OLD.code, OLD.kind, OLD.sender_cost_center_id, OLD.assessment_account_id, OLD.share_basis,
        OLD.statistical_key_figure_id) THEN
    RAISE EXCEPTION 'allocation cycle % keeps its company, code, kind, sender, assessment account, share basis and key figure', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_cycle_identity_kept';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE controlling.allocation_cycle DROP CONSTRAINT allocation_cycle_basis_accounts, DROP COLUMN basis_account_ids;
ALTER TABLE controlling.allocation_cycle DROP CONSTRAINT allocation_cycle_share_basis;
ALTER TABLE controlling.allocation_cycle ADD CONSTRAINT allocation_cycle_share_basis
  CHECK (share_basis IN ('fixed_percentages', 'statistical_key_figure', 'fixed_amounts'));
