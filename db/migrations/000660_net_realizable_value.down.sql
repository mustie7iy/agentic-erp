-- Net realisable values and write-down runs (V373) are refused rather than
-- dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.net_realizable_value) OR EXISTS (SELECT FROM inventory.nrv_run) THEN
    RAISE EXCEPTION 'net realisable values or write-down runs exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
UPDATE ref.permission SET description = 'View the valuations of materials in plants and their price changes' WHERE code = 'inventory.valuation.read';
UPDATE ref.permission SET description = 'Value materials in plants, change their valuation class and change their prices, which revalues their stock'
  WHERE code = 'inventory.valuation.write';
DROP TABLE inventory.nrv_run_line;
DROP TABLE inventory.nrv_run;
DROP TABLE inventory.net_realizable_value;
DROP FUNCTION inventory.net_realizable_value_fixed();
