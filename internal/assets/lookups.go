package assets

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupAssets is a company's fixed assets by number, with their
// descriptions, for the forms that name one (ADR-0087): a retired or
// cancelled asset is marked inactive. An asset number is free text, so
// it and the description are compared in capitals, as the database
// stores them for the prefix indexes (asset_number_norm,
// description_norm).
func LookupAssets(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "assets", Company: lookup.CompanyRequired,
		SQL: `SELECT a.id::text, a.asset_number, a.description, a.status IN ('retired', 'cancelled') FROM assets.asset a
			WHERE a.legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND (a.asset_number_norm ^@ upper($5) OR a.description_norm ^@ upper($5))
				AND a.asset_number COLLATE "C" > $6 ORDER BY a.asset_number COLLATE "C" LIMIT $7`})
}
