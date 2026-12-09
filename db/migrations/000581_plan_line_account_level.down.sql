-- The lines without a center go, since 000164's check, put back, refuses
-- them; the batches that wrote them stay with their counts, as earlier
-- plans stay readable, and lines they replaced stay replaced.
DELETE FROM controlling.plan_line WHERE cost_center_id IS NULL AND profit_center_id IS NULL;
ALTER TABLE controlling.plan_line DROP CONSTRAINT plan_line_at_most_one_center;
ALTER TABLE controlling.plan_line ADD CONSTRAINT plan_line_one_center CHECK (num_nonnulls(cost_center_id, profit_center_id) = 1);
