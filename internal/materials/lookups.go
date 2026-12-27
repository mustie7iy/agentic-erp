package materials

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupMaterials is the tenant's materials by number, each with its
// default description, for the forms that name one (ADR-0087): a blocked
// material is marked inactive. Materials are the tenant's, so no company
// narrows them. A number is free text, so it and the description are
// compared in capitals, as the database stores them for the prefix
// indexes (number_norm, description_norm).
func LookupMaterials(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "materials",
		SQL: `SELECT m.id::text, m.number, m.description, m.status <> 'active' FROM materials.material m
			WHERE (m.number_norm ^@ upper($5) OR m.description_norm ^@ upper($5)) AND m.number COLLATE "C" > $6 ORDER BY m.number COLLATE "C" LIMIT $7`})
}

// LookupUnits is the units of measure by code, as GET /v1/units-of-measure
// has them: the standard units and the tenant's own, a removed one left
// out and a retired one marked inactive. A unit is named by its code and
// has no id to send.
func LookupUnits(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "units of measure",
		SQL: `SELECT '', u.code, u.name, u.retired FROM (SELECT code, name, false AS retired FROM ref.unit_of_measure
				UNION ALL SELECT code, name, retired_at IS NOT NULL FROM materials.unit_of_measure WHERE removed_at IS NULL) u
			WHERE (u.code ^@ upper($5) OR lower(u.name) LIKE lower($4)) AND u.code COLLATE "C" > $6 ORDER BY u.code COLLATE "C" LIMIT $7`})
}
