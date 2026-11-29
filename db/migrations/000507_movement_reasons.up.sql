-- A goods movement's reason (S1c2; ADR-0082 As built S1c2, 03-data-model
-- §3.35): each line of a material document keeps the code of the reason
-- its item named, one the tenant configures for the document's movement
-- type (configuration inventory.movement_types[].reasons, SAP T157D and
-- MSEG-GRUND, from memory), or none. A reversal's lines keep their
-- original's. The configuration, not the database, says which codes a
-- movement type has: a reason is never removed from it once activated.
-- Expand only (06 §6.4): a nullable column the previous version neither
-- reads nor writes.
ALTER TABLE inventory.movement
  ADD COLUMN reason_code text CONSTRAINT movement_reason_code_check CHECK (reason_code ~ '^[A-Z0-9_]{1,10}$');
