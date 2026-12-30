-- The UAE tax registration numbers recorded under AE_TRN, the code the
-- system read a customer's TRN by until now, move to AE_VAT_TRN, the
-- product owner's code of the same number (ADR-0088; product owner
-- 2026-12-30: "Map existing typed values to these codes. List any that do
-- not match for me to review; do not guess or delete them"). It is the one
-- mapping that is certain. Every number under another scheme that is not
-- in the tenant's list stays as it is and is listed by
-- GET /v1/unlisted-tax-numbers.
--
-- A partner that already has an AE_VAT_TRN keeps both rows: which is
-- right is a person's to say, and its AE_TRN is then listed as unlisted.
-- The value is not read (it is encrypted, for the tenant and not for the
-- scheme, so it opens as before) and is not checked against the pattern.
-- A change still waiting for approval would write AE_TRN back when it is
-- applied, so its payload moves too, unless it gives an AE_VAT_TRN
-- besides; decided changes and the audit trail keep what they said.
--
-- Not a rename in two releases (06 §6.4): a server of the previous version
-- still running reads AE_TRN and until it is replaced finds no TRN, which
-- refuses a reverse-charge invoice and leaves a rendered e-invoice to its
-- checks. Master data, so one statement a table.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
UPDATE partner.tax_identifier t SET scheme = 'AE_VAT_TRN', version = t.version + 1
WHERE t.scheme = 'AE_TRN' AND NOT EXISTS (SELECT FROM partner.tax_identifier o
  WHERE o.tenant_id = t.tenant_id AND o.partner_id = t.partner_id AND o.scheme = 'AE_VAT_TRN');
UPDATE partner.partner_change c SET version = c.version + 1, payload = jsonb_set(c.payload, '{tax_identifiers}',
  (SELECT jsonb_agg(CASE WHEN x.item ->> 'scheme' = 'AE_TRN' THEN jsonb_set(x.item, '{scheme}', '"AE_VAT_TRN"') ELSE x.item END ORDER BY x.n)
   FROM jsonb_array_elements(c.payload -> 'tax_identifiers') WITH ORDINALITY AS x (item, n)))
WHERE c.status = 'pending' AND c.payload -> 'tax_identifiers' @> '[{"scheme": "AE_TRN"}]'
  AND NOT c.payload -> 'tax_identifiers' @> '[{"scheme": "AE_VAT_TRN"}]';
