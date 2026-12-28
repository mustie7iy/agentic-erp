DROP TRIGGER asset_norm ON assets.asset;
DROP FUNCTION assets.asset_norm();
ALTER TABLE assets.asset DROP COLUMN asset_number_norm, DROP COLUMN description_norm;
