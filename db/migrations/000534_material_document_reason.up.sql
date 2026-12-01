-- A reversal's own reason (S1c5; ADR-0082 As built S1c5, 03-data-model
-- §3.35): a material document that reverses another may keep the code of
-- the reason it was reversed for, one the tenant configures for its
-- movement type (configuration inventory.movement_types[].reasons, SAP's
-- reason for movement of the reversal movement type, from memory), or
-- none; its lines keep their original's reasons (S1c2). Only a reversal
-- names one. The configuration, not the database, says which codes a
-- movement type has. Expand only (06 §6.4): a nullable column the
-- previous version neither reads nor writes.
ALTER TABLE inventory.material_document
  ADD COLUMN reason_code text
    CONSTRAINT material_document_reason_code_check CHECK (reason_code ~ '^[A-Z0-9_]{1,10}$'),
  ADD CONSTRAINT material_document_reason_reversal CHECK (reason_code IS NULL OR reversal_of_id IS NOT NULL);
