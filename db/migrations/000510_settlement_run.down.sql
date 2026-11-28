-- The previous version neither reads nor writes settlement runs. Their
-- settlements stay (controlling.order_settlement), but a run is the record
-- of what a person started and what became of each order, so a run is
-- refused rather than dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.settlement_run) THEN
    RAISE EXCEPTION 'settlement runs exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE controlling.settlement_run_order;
DROP TABLE controlling.settlement_run;
DROP FUNCTION controlling.settlement_run_open();
