-- Reverts 000713: the previous version reads a UAE tax registration number
-- under AE_TRN, so every AE_VAT_TRN goes back to it, one entered since
-- included, but for a partner that has an AE_TRN too.
SET LOCAL lock_timeout = '5s';
SET LOCAL row_security = off;
UPDATE partner.tax_identifier t SET scheme = 'AE_TRN', version = t.version + 1
WHERE t.scheme = 'AE_VAT_TRN' AND NOT EXISTS (SELECT FROM partner.tax_identifier o
  WHERE o.tenant_id = t.tenant_id AND o.partner_id = t.partner_id AND o.scheme = 'AE_TRN');
UPDATE partner.partner_change c SET version = c.version + 1, payload = jsonb_set(c.payload, '{tax_identifiers}',
  (SELECT jsonb_agg(CASE WHEN x.item ->> 'scheme' = 'AE_VAT_TRN' THEN jsonb_set(x.item, '{scheme}', '"AE_TRN"') ELSE x.item END ORDER BY x.n)
   FROM jsonb_array_elements(c.payload -> 'tax_identifiers') WITH ORDINALITY AS x (item, n)))
WHERE c.status = 'pending' AND c.payload -> 'tax_identifiers' @> '[{"scheme": "AE_VAT_TRN"}]'
  AND NOT c.payload -> 'tax_identifiers' @> '[{"scheme": "AE_TRN"}]';
