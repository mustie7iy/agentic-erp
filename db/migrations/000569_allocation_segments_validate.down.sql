-- Cycles of several senders or segments go, with their runs and the runs'
-- reversals: a version without segments would read such a cycle as its
-- first segment alone, and a center receiving in two of its segments
-- would break allocation_receiver_once, which this down puts back. Their
-- entries stay in the journal. A validated constraint is left valid:
-- 000567's down drops it.
CREATE TEMPORARY TABLE segmented ON COMMIT DROP AS
  SELECT tenant_id, cycle_id FROM controlling.allocation_segment UNION SELECT tenant_id, cycle_id FROM controlling.allocation_sender;
DELETE FROM controlling.allocation_run_reversal v USING controlling.allocation_run r, segmented s
  WHERE r.tenant_id = v.tenant_id AND r.id = v.run_id AND s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_run r USING segmented s WHERE s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_receiver r USING segmented s WHERE s.tenant_id = r.tenant_id AND s.cycle_id = r.cycle_id;
DELETE FROM controlling.allocation_sender;
DELETE FROM controlling.allocation_segment;
DELETE FROM controlling.allocation_cycle c USING segmented s WHERE s.tenant_id = c.tenant_id AND s.cycle_id = c.id;
ALTER TABLE controlling.allocation_receiver ADD CONSTRAINT allocation_receiver_once UNIQUE (tenant_id, cycle_id, cost_center_id);
