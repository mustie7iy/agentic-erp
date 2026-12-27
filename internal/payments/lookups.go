package payments

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupHouseBanks is a company's house banks by code and name, for the
// forms that name one (ADR-0087): no account number, BIC or currency. One
// that is not active is marked inactive.
func LookupHouseBanks(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "house banks", Company: lookup.CompanyRequired,
		SQL: `SELECT id::text, code, name, status <> 'active' FROM payments.house_bank
			WHERE legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND (code ^@ upper($5) OR lower(name) LIKE lower($4))
				AND code COLLATE "C" > $6 ORDER BY code COLLATE "C" LIMIT $7`})
}
