package taxfiling

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupTaxAuthorities is the tax authorities of the registrations
// covering a company the caller may act in, as GET /v1/tax-registrations
// shows them (ADR-0087); of the company asked for when the query names
// one. An authority is a code alone: no id, no name. One whose
// registrations are all inactive is marked inactive.
func LookupTaxAuthorities(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "tax authorities", Company: lookup.CompanyOptional,
		SQL: `SELECT '', authority, '', NOT bool_or(is_active) FROM tax.registration
			WHERE ` + visible + ` AND ($3::uuid IS NULL OR legal_entity_id = $3 OR $3 = ANY(group_member_ids)) AND authority ^@ upper($5)
				AND authority COLLATE "C" > $6
			GROUP BY authority ORDER BY authority COLLATE "C" LIMIT $7`})
}
