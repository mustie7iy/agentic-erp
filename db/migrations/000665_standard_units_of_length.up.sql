-- Centimetres and millimetres as standard units of length (V329; ADR-0082
-- As built V329; 03-data-model §3.2, the reference data, and §3.34):
-- SAP keeps a unit's length, width and height in the unit of dimension
-- MEABM its material master names, often CM or MM (T006's commercial
-- codes, from memory; ISO CMT and MMT), which the platform's standard
-- list lacked, so the material master's load left those dimensions out
-- with a warning. Both join the list every tenant names
-- (ref.unit_of_measure), of dimension length, so the load keeps them as
-- SAP has them, unconverted, as a person's request may.
--
-- A tenant's own unit under either code (V336) is adopted or refused
-- (product owner, 2026-12-25; ADR-0082 As built V329, "The exception").
-- One identical to the standard unit, of dimension length and six
-- decimals (a standard unit's quantities have six, money.QuantityDecimals;
-- its name and external code do not count, nor whether it is retired),
-- is adopted: the tenant's row is deleted and every row naming the code
-- names the standard unit from then on, as units are named by code alone
-- (materials.unit_known; no column or foreign key names a unit's id). One
-- that differs refuses the migration (standard_units_of_length_adopt),
-- naming each tenant, code and difference: quantities kept in it mean
-- something the standard unit would not. A removed unit of either code is
-- deleted whatever it was: no row names it (unit_known reads none
-- removed) and its row alone would refuse the standard one
-- (standard_unit_fixed, 000584, reads removed ones too).
--
-- This file was amended after it merged (batch 145), the one recorded
-- exception to 06 §6.4's rule that a merged migration never changes: a
-- database holding such a unit stops at this migration, so no later one
-- runs to adopt it, and one past it holds none (unit_of_measure_not_standard
-- refuses the code), so the amended file does there what the first did.
--
-- No audit record is written: the trail is the application's hash chain
-- (audit.Write; no migration writes one). Each row deleted is a WARNING
-- naming the tenant and the unit, which PostgreSQL's own log keeps
-- (log_min_messages is warning unless the server lowers it); the migrator
-- shows no message of the server's but an error's, so what the operator
-- does about a refusal is in the error's message, not in a hint.
--
-- Expand only (06 §6.4): two rows the previous version reads as it reads
-- any unit of the list.

-- The tenants' own units are locked from the guard to the insert (SHARE
-- ROW EXCLUSIVE, which the trigger set aside below takes too; as 000585
-- locks what its guard reads): a tenant's CM or MM written in between
-- would otherwise pass both triggers unseen, each blind to the other's
-- uncommitted row, and leave two units of one code. A request naming a
-- tenant's CM or MM holds that row FOR SHARE (unit_known), so the delete
-- waits for it to commit; one arriving after the delete waits for this
-- transaction and then fails once on the unit gone, and names the
-- standard unit when sent again. The migration's own waits end after 5 s.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off; -- the guard reads every tenant's units: a role held to row-level security fails here, not on zero rows (06 §6.4)
LOCK TABLE materials.unit_of_measure IN SHARE ROW EXCLUSIVE MODE;
DO $$
DECLARE
  differing text;
  u record;
BEGIN
  SELECT string_agg(format('tenant %s''s unit %s (%s)', t.tenant_id, t.code, concat_ws(' and ',
      CASE WHEN t.dimension IS DISTINCT FROM 'length' THEN 'of dimension ' || coalesce(t.dimension, 'none') || ', not length' END,
      CASE WHEN t.decimals <> 6 THEN 'of ' || t.decimals || ' decimals, not 6' END)), '; ' ORDER BY t.tenant_id, t.code)
    INTO differing
    FROM materials.unit_of_measure t
    WHERE t.code IN ('CM', 'MM') AND t.removed_at IS NULL AND (t.dimension IS DISTINCT FROM 'length' OR t.decimals <> 6);
  IF differing IS NOT NULL THEN
    RAISE EXCEPTION 'a tenant''s own unit differs from the standard unit of its code and is not adopted: %; 000665 is not applied. '
      'Settle each with its tenant and migrate again: a unit no row names is removed by the tenant (removeUnitOfMeasure) and is then '
      'deleted here; one in use is not recoded and waits for the product owner''s decision (ADR-0082 As built V329)', differing
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'standard_units_of_length_adopt';
  END IF;
  FOR u IN SELECT t.tenant_id, t.code, t.removed_at IS NOT NULL AS removed FROM materials.unit_of_measure t
    WHERE t.code IN ('CM', 'MM') ORDER BY t.tenant_id, t.code
  LOOP
    RAISE WARNING '000665: tenant %''s own unit % (%) gives way to the standard unit', u.tenant_id, u.code,
      CASE WHEN u.removed THEN 'removed' ELSE 'identical, adopted' END;
  END LOOP;
END $$;
-- unit_of_measure_fixed refuses deleting a unit a row names, and reads
-- for the session's tenant only; it is set aside for these rows alone,
-- which the rows naming them outlive by design.
ALTER TABLE materials.unit_of_measure DISABLE TRIGGER unit_of_measure_fixed;
DELETE FROM materials.unit_of_measure WHERE code IN ('CM', 'MM');
ALTER TABLE materials.unit_of_measure ENABLE TRIGGER unit_of_measure_fixed;
INSERT INTO ref.unit_of_measure (code, name, dimension) VALUES ('CM', 'Centimetre', 'length'), ('MM', 'Millimetre', 'length');
