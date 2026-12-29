package procurement

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupItemKeys is the item keys of the active catalog items, each once
// whatever the supplier: of the company asked for, or of every company
// the caller may act in (ADR-0087 As built, lane lkk). Several suppliers
// may offer one key under descriptions of their own, so a key is shown by
// itself, not by one supplier's wording, and searched whatever the case.
// A retired item's key is no longer offered.
func LookupItemKeys(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "item keys of catalog items", Company: lookup.CompanyOptional,
		SQL: `SELECT DISTINCT '', c.item_key, c.item_key, false FROM procurement.catalog_item c
			WHERE c.status = 'active' AND ($1 OR c.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR c.legal_entity_id = $3)
				AND lower(c.item_key) LIKE lower($4)`})
}
