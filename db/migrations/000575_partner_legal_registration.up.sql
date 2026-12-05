-- A business partner's legal registration (ADR-0061 As built A002;
-- 03-data-model §3.6; product owner 2026-12-03): what a UAE commercial
-- invoice or credit note (480, 81) names as the buyer's legal registration
-- identifier (IBT-047) with its type (BTAE-16) and, by type, a trade
-- licence's issuing authority (BTAE-11) or a passport's issuing country
-- (BTAE-19): OpenPeppol PINT AE Billing 1.0.4, IBR-136-AE, IBR-180-AE,
-- IBR-183-AE, IBR-101-AE, IBR-010-AE, IBR-011-AE.
--
-- One per partner, set and replaced by its approved partner changes, never
-- removed. The identifier is a national identifier when the partner is a
-- person (an Emirates ID, a passport), so it is sealed as tax identifiers
-- are (ADR-0018; 01-requirements: field-level encryption for national
-- identifiers), its last four characters kept to show; a deletion run
-- blanks both (ADR-0079 §12).
--
-- Expand only (06 §6.4): a new table the release before neither writes nor
-- reads.
CREATE TABLE partner.legal_registration (
  tenant_id          uuid NOT NULL,
  partner_id         uuid NOT NULL,
  type               text NOT NULL CONSTRAINT legal_registration_type_check CHECK (type IN ('TL', 'CL', 'EID', 'PAS', 'CD')),
  identifier_cipher  bytea NOT NULL,
  identifier_last4   text NOT NULL CONSTRAINT legal_registration_last4_check CHECK (char_length(identifier_last4) BETWEEN 1 AND 4),
  -- A trade licence's issuing authority (BTAE-11), required for one; an
  -- Emirates ID's, a cabinet decision's or a CL's may be given.
  authority          text CONSTRAINT legal_registration_authority_check CHECK (char_length(authority) BETWEEN 1 AND 200),
  -- A passport's issuing country (BTAE-19), ISO 3166-1 alpha-2, required for
  -- a passport and for nothing else.
  passport_country   text CONSTRAINT legal_registration_passport_country_check CHECK (passport_country ~ '^[A-Z]{2}$'),
  version            integer NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  created_by         uuid NOT NULL,
  updated_at         timestamptz NOT NULL DEFAULT now(),
  updated_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, partner_id),
  FOREIGN KEY (tenant_id, partner_id) REFERENCES partner.business_partner (tenant_id, id),
  CONSTRAINT legal_registration_by_type CHECK ((type <> 'TL' OR authority IS NOT NULL)
    AND (type = 'PAS') = (passport_country IS NOT NULL) AND (type <> 'PAS' OR authority IS NULL))
);
CREATE TRIGGER legal_registration_touch BEFORE UPDATE ON partner.legal_registration FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('partner.legal_registration'::regclass);
