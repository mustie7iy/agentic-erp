-- A material's status at a plant (S1a5; ADR-0082 As built S1a5;
-- 03-data-model §3.34): one of the configuration's plant statuses
-- (materials.plant_statuses[], each saying whether it refuses new
-- purchase order items, new sales order items and the planning run's
-- proposals for the material at the plant), in force from its valid-from
-- day, the plant company's day, or at once when it names none (SAP
-- MARC's MMSTA and MMSTD, from memory). The code is checked against the
-- configuration by the application, as a material group is (S1a4); the
-- database holds its form. Expand only (06 §6.4): two nullable columns the
-- previous version neither reads nor writes.
ALTER TABLE materials.plant_data
  ADD COLUMN status text CONSTRAINT plant_data_status_check CHECK (status ~ '^[A-Z0-9_-]{1,9}$'),
  ADD COLUMN status_valid_from date,
  ADD CONSTRAINT plant_data_status_valid_from_check CHECK (status_valid_from IS NULL OR status IS NOT NULL);
GRANT UPDATE (status, status_valid_from) ON materials.plant_data TO erp_app;
