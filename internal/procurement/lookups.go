package procurement

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupItemKeys is the item keys of the active catalog items, each once
// whatever the supplier: of the company asked for, or of every company
// the caller may act in (ADR-0087 As built, lane lkk). Several suppliers
// may offer one key under descriptions of their own, so a key is shown by
// itself, not by one supplier's wording. A retired item's key is no
// longer offered.
//
// The page is read here, not around the query, as the price records'
// keys are (sales.LookupItemKeys): the keys after the cursor in their
// byte order from catalog_item_key_order, a typed prefix, whatever its
// case, on the stored capitals (item_key_norm, catalog_item_key_prefix;
// migrations 000704, 000707 and 000708).
func LookupItemKeys(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "item keys of catalog items", Company: lookup.CompanyOptional,
		SQL: `SELECT '', k.item_key, k.item_key, false FROM (SELECT DISTINCT c.item_key COLLATE "C" AS item_key FROM procurement.catalog_item c
			WHERE c.status = 'active' AND ($1 OR c.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR c.legal_entity_id = $3)
				AND c.item_key_norm ^@ upper($5) AND c.item_key COLLATE "C" > $6
			ORDER BY 1 LIMIT $7) k`})
}
