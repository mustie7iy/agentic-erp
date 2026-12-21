-- Scrapping out of quality inspection or blocked stock (V354; ADR-0082
-- As built V354; 03-data-model §3.35): a person scraps stock held in
-- quality inspection (553) or blocked (555) as he scraps unrestricted
-- stock (551), each line moving that stock type, and reverses each by
-- the type after it (554, 556), as 000513's reversal trigger pairs every
-- forward type with the one after it (SAP's numbers, from memory).
-- movement_stock already takes a line of any stock type (000513), so only
-- the material document's checks widen. Expand only (06 §6.4): the checks
-- widened NOT VALID (validated by 000591), which the previous version,
-- writing none of the four types, always passes.
ALTER TABLE inventory.material_document
  DROP CONSTRAINT material_document_movement_type_check,
  ADD CONSTRAINT material_document_movement_type_check
    CHECK (movement_type IN ('101', '102', '122', '123', '351', '501', '502', '561', '562', '201', '202', '551', '552', '553', '554', '555', '556',
                             '311', '312', '301', '302', '601', '602', '643', '653', '701', '702', '321', '322', '343', '344', '349', '350')) NOT VALID,
  DROP CONSTRAINT material_document_reversal_check,
  ADD CONSTRAINT material_document_reversal_check
    CHECK (movement_type IN ('321', '322', '343', '344', '349', '350')
      OR (reversal_of_id IS NOT NULL) = (movement_type IN ('102', '123', '502', '562', '202', '552', '554', '556', '312', '302', '602'))) NOT VALID;
