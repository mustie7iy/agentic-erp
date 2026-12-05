-- A legal hold, active or released, would be dropped with its table, and
-- with it what the runs must not touch and who placed it and why; a
-- subject skipped for a hold has no place in the narrower check. Either
-- refuses the down rather than losing it (06 §6.4: a down migration loses
-- no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM records.legal_hold) OR EXISTS (SELECT FROM records.deletion_run_subject WHERE skip_reason = 'legal_hold') THEN
    RAISE EXCEPTION 'legal holds, or subjects skipped for one, exist; 000574 cannot be reverted without losing them (legal_holds_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'legal_holds_kept';
  END IF;
END $$;
DELETE FROM identity.sod_rule WHERE permission_a = 'records.legal_hold.manage' OR permission_b = 'records.legal_hold.manage';
DELETE FROM identity.role_permission WHERE permission_code = 'records.legal_hold.manage';
DELETE FROM ref.permission WHERE code = 'records.legal_hold.manage';
ALTER TABLE records.deletion_run_subject DROP CONSTRAINT deletion_run_subject_skip_reason_check,
  ADD CONSTRAINT deletion_run_subject_skip_reason_check CHECK (skip_reason IN ('already_deleted', 'block_lifted', 'blocked_again', 'open_item'));
DROP TABLE records.legal_hold;
DROP FUNCTION records.check_legal_hold_change();
