-- Validates 000597's widened checks (V432): every row the previous
-- version wrote passes them.
ALTER TABLE inventory.material_document VALIDATE CONSTRAINT material_document_movement_type_check;
ALTER TABLE inventory.material_document VALIDATE CONSTRAINT material_document_reversal_check;
ALTER TABLE inventory.material_document VALIDATE CONSTRAINT material_document_reference;
