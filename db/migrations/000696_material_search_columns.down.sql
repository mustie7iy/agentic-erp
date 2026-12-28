DROP TRIGGER material_norm ON materials.material;
DROP FUNCTION materials.material_norm();
ALTER TABLE materials.material DROP COLUMN number_norm, DROP COLUMN description_norm;
