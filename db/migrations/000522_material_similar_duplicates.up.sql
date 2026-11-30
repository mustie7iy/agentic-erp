-- Similar descriptions (S1b2; ADR-0082 As built S1b2; 03-data-model
-- §3.34): while the configuration sets
-- materials.duplicate_check.similarity_threshold, a material's create
-- change lists, beside the materials of its very description, those with
-- a description in its language similar to its own (pg_trgm's trigram
-- similarity, the indexes 000523 and 000524 build), and is applied only
-- once a person has confirmed the new material is none of them.
--
-- pg_trgm is a contrib extension of PostgreSQL itself, trusted (a
-- database owner creates it, as btree_gist, 000001), in the PostgreSQL 17
-- images the cells and tests run. Created in schema public by name, unlike
-- btree_gist (000001, created without a schema and used only through its
-- operator classes, unqualified): the duplicate check calls
-- public.similarity and OPERATOR(public.%), so the schema is not left to
-- the migrating role's search_path.
--
-- Expand only (06 §6.4): an extension and three columns the previous
-- version neither writes nor reads, with a constant default; its changes
-- keep the default (no confirmation required), as every change before.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

-- duplicate_confirmation_required: the create listed a similar material
-- (possible_duplicates' reason similar_description); duplicates_confirmed_by
-- and _at: who confirmed it is none of them, and when, once.
ALTER TABLE materials.material_change
  ADD COLUMN duplicate_confirmation_required boolean NOT NULL DEFAULT false,
  ADD COLUMN duplicates_confirmed_by uuid,
  ADD COLUMN duplicates_confirmed_at timestamptz,
  ADD CONSTRAINT material_change_duplicates_confirmed_check CHECK ((duplicates_confirmed_by IS NULL) = (duplicates_confirmed_at IS NULL)
    AND (duplicates_confirmed_at IS NULL OR duplicate_confirmation_required)),
  ADD CONSTRAINT material_change_confirmation_kind_check CHECK (NOT duplicate_confirmation_required OR kind = 'create');
