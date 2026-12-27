package controlling

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupInternalOrders is a company's internal orders by code, for the
// forms that name one (ADR-0087): a closed order, which takes no more
// postings, is marked inactive.
func LookupInternalOrders(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "internal orders", Company: lookup.CompanyRequired,
		SQL: `SELECT id::text, code, name, status = 'closed' FROM controlling.internal_order
			WHERE legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND (starts_with(code, upper($5)) OR lower(name) LIKE lower($4))
				AND code > $6 ORDER BY code LIMIT $7`})
}

// LookupPlanCategories is the tenant's plan categories (plan versions) by
// code. A locked category still names a plan to read, so none is inactive.
func LookupPlanCategories(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "plan categories",
		SQL: `SELECT id::text, code, name, false FROM controlling.plan_category
			WHERE (starts_with(code, upper($5)) OR lower(name) LIKE lower($4)) AND code > $6 ORDER BY code LIMIT $7`})
}
