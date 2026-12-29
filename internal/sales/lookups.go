package sales

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupItemKeys is the item keys the price records name, each once: of
// the company asked for, or of every company the caller may act in
// (ADR-0087 As built, lane lkk). An item key is free text, compared
// exactly, and a price record holds no name beside it, so a key is shown
// by itself. An item without a unit price is priced by such a record, so
// these are the keys an order or a quotation can be entered with by the
// key alone.
//
// Many records name one key (a record a customer and a validity), so the
// page is read here, not around the query: the keys after the cursor in
// their byte order from price_item_key_order, until the limit is
// reached, and a typed prefix, whatever its case, on the stored capitals
// (item_key_norm, price_item_key_prefix; migrations 000704 to 000706).
// lookup.Rows applies the cursor and the limit again around it, so the
// rule stays one.
func LookupItemKeys(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "item keys of price records", Company: lookup.CompanyOptional,
		SQL: `SELECT '', k.item_key, k.item_key, false FROM (SELECT DISTINCT p.item_key COLLATE "C" AS item_key FROM sales.price p
			WHERE ($1 OR p.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR p.legal_entity_id = $3)
				AND p.item_key_norm ^@ upper($5) AND p.item_key COLLATE "C" > $6
			ORDER BY 1 LIMIT $7) k`})
}
