-- migrate:no-transaction
-- V311 (ADR-0084 As built V311; 03-data-model §3.37): a material's read
-- shows its planning data at each of its plants, read by material for a
-- page of materials (mrp.Plans.PlantPlans), as listMaterialPlans' filter
-- by material reads them; material_plan_once's key leads with the plant.
-- tenant_id leads it. Built concurrently (06 §6.4); a failed build leaves
-- an invalid index, dropped by hand before the retry.
CREATE INDEX CONCURRENTLY material_plan_by_material ON mrp.material_plan (tenant_id, material_id, plant_id);
