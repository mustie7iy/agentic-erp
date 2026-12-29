package sales

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupItemKeys is the item keys the price records name, each once: of
// the company asked for, or of every company the caller may act in
// (ADR-0087 As built, lane lkk). An item key is free text, compared
// exactly, and a price record holds no name beside it, so a key is shown
// by itself and searched whatever the case. An item without a unit
// price is priced by such a record, so these are the keys an order or a
// quotation can be entered with by the key alone.
func LookupItemKeys(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "item keys of price records", Company: lookup.CompanyOptional,
		SQL: `SELECT DISTINCT '', p.item_key, p.item_key, false FROM sales.price p
			WHERE ($1 OR p.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR p.legal_entity_id = $3)
				AND lower(p.item_key) LIKE lower($4)`})
}
