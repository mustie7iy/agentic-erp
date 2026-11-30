-- migrate:no-transaction
DROP INDEX CONCURRENTLY IF EXISTS materials.material_description_text_similar;
