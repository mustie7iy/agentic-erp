-- Pick lists (ADR-0087; product owner 2026-12-27, decision D1): the two
-- permissions of the one lookup operation, GET /v1/lookups/{kind}, which
-- answers a pick list's entries by code and name and nothing else of a
-- record. A tenant grants them with the roles that fill forms; holding a
-- kind's full read permission does not stand in for them.
--
-- Expand only (06 §6.4): two more rows of the catalog, which the previous
-- version neither names in its contract nor checks.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('lookup.code.read', 'Read the pick lists of codes and non-personal master data, by code and name only', false),
  ('lookup.party.read', 'Read the pick lists of customers, suppliers, employees and users, by code and name only', false);
