-- Reverses 000595. A down migration loses no data (06 §6.4): the revert
-- is refused while a batch is recorded (price_batches_kept), which would
-- go with its table while its records stayed without the batch that
-- recorded them.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM sales.price_batch) THEN
    RAISE EXCEPTION 'price batches are recorded: reverting 000595 would lose them (price_batches_kept)'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'price_batches_kept';
  END IF;
END $$;
DROP INDEX sales.price_by_batch;
ALTER TABLE sales.price DROP CONSTRAINT price_batch_fk, DROP COLUMN batch_id;
DROP TABLE sales.price_batch;
