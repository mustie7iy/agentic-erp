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
// columns the indexes of 000693 and 000694 serve.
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
					AND (p.number ^@ upper($5) OR p.name_norm ^@ upper(regexp_replace($5, '\s+', ' ', 'g')))
					AND p.number COLLATE "C" > $6 ORDER BY p.number COLLATE "C" LIMIT $7`})
	}
}
