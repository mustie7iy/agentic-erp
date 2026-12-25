-- Reverts 000665: refused while a row of any tenant names CM or MM in a
-- column that names a unit, so nothing is left naming a unit the list no
-- longer has (06 §6.4: a down migration loses no data). The columns are
-- those materials.unit_known guards, read from its triggers as 000584's
-- materials.unit_in_use reads them; unit_in_use itself is not called, as
-- it reads the session's tenant only and this guard reads every tenant's.
-- standard_unit_fixed refuses deleting a standard unit; it is set aside
-- for the two rows alone.
-- A tenant's own CM or MM the up adopted or deleted (product owner,
-- 2026-12-25; ADR-0082 As built V329, "The exception") is not made
-- again: the up kept nothing of it, and where a row still names the code
-- the guard above refuses this down anyway. After it the tenant may make
-- the unit anew (createUnitOfMeasure).
-- The two rows are locked first (FOR UPDATE, which a row naming either
-- waits for: materials.unit_known holds the unit FOR KEY SHARE), so a
-- request already writing CM or MM commits before the guard reads, and
-- one after it fails on the unit gone rather than name it.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
SELECT FROM ref.unit_of_measure WHERE code IN ('CM', 'MM') FOR UPDATE;
DO $$
DECLARE
  t record;
  used boolean;
BEGIN
  -- tgargs is NUL-separated (encode(..., 'escape') renders NUL as \000);
  -- unit_known's arguments are its constraint's name and, second, the column.
  FOR t IN SELECT DISTINCT tr.tgrelid::regclass AS tbl, (string_to_array(encode(tr.tgargs, 'escape'), '\000'))[2] AS col
    FROM pg_trigger tr JOIN pg_class c ON c.oid = tr.tgrelid
    WHERE tr.tgfoid = 'materials.unit_known'::regproc AND NOT c.relispartition
    ORDER BY 1, 2
  LOOP
    EXECUTE format('SELECT EXISTS (SELECT FROM %s WHERE %I IN (''CM'', ''MM''))', t.tbl, t.col) INTO used;
    IF used THEN
      RAISE EXCEPTION '%.% names a unit CM or MM; 000665 is not reverted', t.tbl, t.col
        USING ERRCODE = 'object_in_use', CONSTRAINT = 'standard_units_of_length_down';
    END IF;
  END LOOP;
END $$;
ALTER TABLE ref.unit_of_measure DISABLE TRIGGER standard_unit_fixed;
DELETE FROM ref.unit_of_measure WHERE code IN ('CM', 'MM');
ALTER TABLE ref.unit_of_measure ENABLE TRIGGER standard_unit_fixed;
