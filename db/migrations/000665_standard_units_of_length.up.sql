-- Centimetres and millimetres as standard units of length (V329; ADR-0082
-- As built V329; 03-data-model §3.2, the reference data, and §3.34):
-- SAP keeps a unit's length, width and height in the unit of dimension
-- MEABM its material master names, often CM or MM (T006's commercial
-- codes, from memory; ISO CMT and MMT), which the platform's standard
-- list lacked, so the material master's load left those dimensions out
-- with a warning. Both join the list every tenant names
-- (ref.unit_of_measure), of dimension length, so the load keeps them as
-- SAP has them, unconverted, as a person's request may. A tenant that
-- made a unit of its own under either code (V336) keeps it, and this
-- migration fails rather than give two units one code: the trigger
-- standard_unit_fixed (000584) raises unit_of_measure_not_standard,
-- "unit CM is a unit of a tenant's own", naming the code. ADR-0082 As
-- built V329 says how the operator settles it before running again.
--
-- Expand only (06 §6.4): two rows the previous version reads as it reads
-- any unit of the list.

-- The tenants' own units are locked from the guard to the insert (SHARE,
-- as 000585 locks what its guard reads): a tenant's CM or MM written in
-- between would otherwise pass both triggers unseen, each blind to the
-- other's uncommitted row, and leave two units of one code.
SET LOCAL lock_timeout = '5s';
LOCK TABLE materials.unit_of_measure IN SHARE MODE;
INSERT INTO ref.unit_of_measure (code, name, dimension) VALUES ('CM', 'Centimetre', 'length'), ('MM', 'Millimetre', 'length');
