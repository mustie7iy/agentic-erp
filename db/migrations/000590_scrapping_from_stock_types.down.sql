-- Refused while a scrapping out of quality inspection or blocked stock
-- exists: its stock would be moved by a type the restored checks refuse,
-- and deleting it would change the stock it moved.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM inventory.material_document WHERE movement_type IN ('553', '554', '555', '556')) THEN
    RAISE EXCEPTION 'scrappings out of quality inspection or blocked stock exist; 000590 cannot be reverted'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- 000514's checks, validated: every row passes them once the four types
-- are gone.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '311', '312', '301', '302', '601', '602',
                             '643', '653', '701', '702', '321', '322', '343', '344', '349', '350')),
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK (movement_type IN ('321', '322', '343', '344', '349', '350')
      OR (reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '312', '302', '602')));
