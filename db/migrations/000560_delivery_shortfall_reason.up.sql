-- A delivery closed short with a reason for the shortfall (S2b8; ADR-0083
-- As built S2b8; 03-data-model §3.36). Closing a delivery short (S2b6)
-- names a reason of the configuration (shipping.shortfall_reasons), whose
-- code and description as it was then the delivery keeps, and an optional
-- note, kept as the cancellation's reason is (S2b7). A tenant with no
-- reason configured closes short as before, with neither.
--
-- Expand only (06 §6.4): nullable columns the previous version neither
-- reads nor writes, a check over them and the status alone, and the grant
-- closing short needs. Once closed short a delivery changes no more but
-- for its shipment and its partial goods issues' reversals (000508's
-- outbound_delivery_open compares the whole row, these columns with it).
ALTER TABLE shipping.outbound_delivery
  ADD COLUMN shortfall_reason_code text,
  ADD COLUMN shortfall_reason text,
  ADD COLUMN shortfall_note text,
  -- The code and its description together, as the configuration's (1 to 10 capitals, digits or underscores; 1 to 80
  -- characters); a note not white space and at most 2000 characters, as a cancellation's reason; any of them only on a
  -- delivery closed short.
  ADD CONSTRAINT outbound_delivery_shortfall_reason CHECK ((shortfall_reason_code IS NULL) = (shortfall_reason IS NULL)
    AND shortfall_reason_code ~ '^[A-Z0-9_]{1,10}$' AND char_length(shortfall_reason) BETWEEN 1 AND 80
    AND btrim(shortfall_note) <> '' AND char_length(shortfall_note) <= 2000
    AND (status = 'closed_short' OR (shortfall_reason_code IS NULL AND shortfall_note IS NULL)));
GRANT UPDATE (shortfall_reason_code, shortfall_reason, shortfall_note) ON shipping.outbound_delivery TO erp_app;
