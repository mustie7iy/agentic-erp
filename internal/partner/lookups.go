package partner

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupPartners is the pick list of the tenant's business partners by
// number (ADR-0087): those with the role (supplier, customer), every
// partner for "". With a company, the partners set up in it: suppliers by
// their company data, customers by theirs, either for no role. A partner
// that is not active is marked inactive. A partner whose personal data is
// blocked or deleted is left out: its name is not to be shown or
// confirmed (ADR-0079), and nothing new is entered for it.
//
// The number is kept in capitals and the name has a normalised copy
// (name_norm: capitals, single spaces), so both prefixes are compared on
// columns the indexes of 000694 and 000695 serve.
func LookupPartners(role string) lookup.Provider {
	return func(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
		return lookup.Rows(ctx, q, lookup.Select{Kind: "business partners", Company: lookup.CompanyOptional, Args: []any{role},
			SQL: `SELECT p.id::text, p.number, p.name, p.status <> 'active' FROM partner.business_partner p
				WHERE p.personal_data_blocked_at IS NULL
					AND ($8 = '' OR EXISTS (SELECT FROM partner.partner_role r WHERE r.tenant_id = p.tenant_id AND r.partner_id = p.id AND r.role = $8))
					AND ($3::uuid IS NULL OR (($1 OR $3 = ANY($2)) AND (
						($8 <> 'customer' AND EXISTS (SELECT FROM partner.supplier_company s
							WHERE s.tenant_id = p.tenant_id AND s.partner_id = p.id AND s.legal_entity_id = $3))
						OR ($8 <> 'supplier' AND EXISTS (SELECT FROM partner.customer_company c
							WHERE c.tenant_id = p.tenant_id AND c.partner_id = p.id AND c.legal_entity_id = $3)))))
					AND (p.number ^@ upper($5) OR p.name_norm ^@ upper(regexp_replace($5, '\s+', ' ', 'g')))`})
	}
}

// LookupTaxNumberSchemes is the schemes a partner's tax number is given
// under, each once: those the tenant's partners hold, and the one scheme
// the system itself reads (UAETaxRegistration, which a reverse-charge
// supply and a UAE tax invoice look for). Nothing else defines the set:
// a scheme is any text of the form CC_NAME, and neither the
// configuration nor a country pack lists a country's schemes, so none is
// invented here and a scheme no partner holds yet is not offered
// (ADR-0087 As built, lane lkk). A scheme names no person and is kept
// when a partner's personal data is deleted, so every partner's count.
// It has no name of its own, so its code is shown; one past an entry's
// 100 characters, which the table does not forbid, is left out. The
// schemes are a handful among every partner's tax numbers, so each is
// found by a probe of tax_identifier_fingerprint (lookup.Distinct).
func LookupTaxNumberSchemes(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "tax number schemes", Args: []any{UAETaxRegistration},
		SQL: `SELECT '', s.scheme, s.scheme, false FROM (SELECT u.value AS scheme FROM (` + lookup.Distinct("t.scheme", "partner.tax_identifier t", "") + `) u
				WHERE char_length(u.value) <= 100 UNION SELECT $8::text) s
			WHERE s.scheme ^@ upper($5)`})
}
