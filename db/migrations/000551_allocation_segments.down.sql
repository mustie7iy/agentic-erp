-- Cycles of several senders or segments go, with their runs and the runs'
-- reversals: a version without segments would read such a cycle as its
-- first segment alone. Their entries stay in the journal.
CREATE TEMPORARY TABLE segmented ON COMMIT DROP AS
  SELECT tenant_id, cycle_id FROM controlling.allocation_segment UNION SELECT tenant_id, cycle_id FROM controlling.allocation_sender;
DELETE FROM controlling.allocation_run_reversal v USING controlling.allocation_run r, segmented s
  WHERE r.tenant_id = v.tenant_id AND r.id = v.run_id AND s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_run r USING segmented s WHERE s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_receiver r USING segmented s WHERE s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_sender;
DELETE FROM controlling.allocation_segment;
DELETE FROM controlling.allocation_cycle c USING segmented s WHERE s.tenant_id = c.tenant_id AND s.cycle_id = c.id;

-- 000387's function.
CREATE OR REPLACE FUNCTION controlling.allocation_shares_whole(tenant uuid, cycle uuid) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
  total bigint;
  shared bigint;
  amounts bigint;
  receivers bigint;
  sender uuid;
  basis text;
BEGIN
  SELECT sender_cost_center_id, share_basis INTO sender, basis FROM controlling.allocation_cycle WHERE tenant_id = tenant AND id = cycle;
  SELECT coalesce(sum(share_bp), 0), count(share_bp), count(amount), count(*) INTO total, shared, amounts, receivers
    FROM controlling.allocation_receiver WHERE tenant_id = tenant AND cycle_id = cycle;
  IF basis = 'fixed_percentages' AND (total <> 10000 OR shared <> receivers OR amounts <> 0) THEN
    RAISE EXCEPTION 'the shares of allocation cycle % add up to % basis points, not 10000, or a receiver has none or an amount', cycle, total
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_shares_whole';
  END IF;
  IF basis <> 'fixed_percentages' AND (shared <> 0 OR receivers = 0 OR amounts <> CASE WHEN basis = 'fixed_amounts' THEN receivers ELSE 0 END) THEN
    RAISE EXCEPTION 'allocation cycle % takes its shares from %, so it has receivers, none has a share of its own, and each has an amount exactly by fixed amounts',
      cycle, basis USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_shares_by_basis';
  END IF;
  IF EXISTS (SELECT 1 FROM controlling.allocation_receiver WHERE tenant_id = tenant AND cycle_id = cycle AND cost_center_id = sender) THEN
    RAISE EXCEPTION 'allocation cycle % names its sender as a receiver', cycle
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_not_sender';
  END IF;
END $$;
DROP TRIGGER allocation_run_senders_known ON controlling.allocation_run;
DROP FUNCTION controlling.allocation_run_senders_known();
ALTER TABLE controlling.allocation_run DROP COLUMN sender_count;
DROP TABLE controlling.allocation_sender, controlling.allocation_segment;
DROP FUNCTION controlling.check_allocation_segment_shares();
ALTER TABLE controlling.allocation_receiver ADD CONSTRAINT allocation_receiver_once UNIQUE (tenant_id, cycle_id, cost_center_id);
ALTER TABLE controlling.allocation_receiver DROP CONSTRAINT allocation_receiver_position, DROP CONSTRAINT allocation_receiver_segment, DROP COLUMN segment;
ALTER TABLE controlling.allocation_receiver ADD CONSTRAINT allocation_receiver_position_check CHECK (position BETWEEN 1 AND 100);
