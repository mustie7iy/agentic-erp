-- Mass changes of materials (V342; ADR-0082 As built V342; 03-data-model
-- §3.34): one request sets the same material group, or the same status at
-- one plant, on up to 500 materials at once (SAP MM17's mass maintenance,
-- governed as SAP MDG's mass change request is: one change request for
-- many objects, one approval). The mass change opens a pending material
-- change of each material it changes, as a single change does, under one
-- approval request; approved, every one is applied; rejected or
-- withdrawn, every one is closed alike. Numbered MM and eight digits by
-- the context, once in the tenant. Expand only (06 §6.4): a new table and
-- a nullable column the previous version neither reads nor writes.
CREATE TABLE materials.material_mass_change (
  tenant_id            uuid NOT NULL,
  id                   uuid NOT NULL,
  number               text NOT NULL CONSTRAINT material_mass_change_number_check CHECK (number ~ '^MM[0-9]{8}$'),
  -- What it sets (the group, or a plant's status) and the materials it
  -- left as they were, already so.
  payload              jsonb NOT NULL CONSTRAINT material_mass_change_payload_object CHECK (jsonb_typeof(payload) = 'object'),
  reason               text NOT NULL DEFAULT '' CONSTRAINT material_mass_change_reason_check CHECK (length(reason) <= 500),
  status               text NOT NULL CONSTRAINT material_mass_change_status_check CHECK (status IN ('pending', 'applied', 'rejected', 'cancelled')),
  materials_changed    integer NOT NULL CONSTRAINT material_mass_change_materials_changed_check CHECK (materials_changed BETWEEN 1 AND 500),
  workflow_request_id  uuid,              -- workflow context: its approval request
  requested_by         uuid NOT NULL,
  applied_at           timestamptz,
  version              integer NOT NULL DEFAULT 1 CONSTRAINT material_mass_change_version_check CHECK (version >= 1),
  created_at           timestamptz NOT NULL DEFAULT now(),
  created_by           uuid NOT NULL,
  updated_at           timestamptz NOT NULL DEFAULT now(),
  updated_by           uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT material_mass_change_number_once UNIQUE (tenant_id, number),
  CONSTRAINT material_mass_change_applied_check CHECK ((status = 'applied') = (applied_at IS NOT NULL))
);
-- The tenant's mass changes in the order they were requested, in the
-- order the list's pages are read.
CREATE INDEX material_mass_change_by_created ON materials.material_mass_change (tenant_id, created_at, id);
CREATE TRIGGER material_mass_change_touch BEFORE UPDATE ON materials.material_mass_change FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('materials.material_mass_change'::regclass);

-- A material change a mass change opened names it.
ALTER TABLE materials.material_change
  ADD COLUMN mass_change_id uuid,
  ADD CONSTRAINT material_change_mass_change_fkey FOREIGN KEY (tenant_id, mass_change_id)
    REFERENCES materials.material_mass_change (tenant_id, id);
-- A mass change's material changes, by material, as its read and its
-- decision read them.
CREATE INDEX material_change_by_mass_change ON materials.material_change (tenant_id, mass_change_id, material_id) WHERE mass_change_id IS NOT NULL;
