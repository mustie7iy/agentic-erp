-- Validates 000590's widened checks (V354): every row the previous
-- version wrote passes them.
ALTER TABLE inventory.material_document VALIDATE CONSTRAINT material_document_movement_type_check;
ALTER TABLE inventory.material_document VALIDATE CONSTRAINT material_document_reversal_check;
