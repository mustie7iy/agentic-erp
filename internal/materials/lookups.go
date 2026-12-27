package materials

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupMaterials is the tenant's materials by number, each with its
// default description, for the forms that name one (ADR-0087): a blocked
// material is marked inactive. Materials are the tenant's, so no company
// narrows them; a number is free text, compared whatever the case.
func LookupMaterials(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "materials",
		SQL: `SELECT m.id::text, m.number, m.description, m.status <> 'active' FROM materials.material m
			WHERE (lower(m.number) LIKE lower($4) OR lower(m.description) LIKE lower($4)) AND m.number > $6 ORDER BY m.number LIMIT $7`})
}

// LookupUnits is the units of measure by code, as GET /v1/units-of-measure
// has them: the standard units and the tenant's own, a removed one left
// out and a retired one marked inactive. A unit is named by its code and
// has no id to send.
func LookupUnits(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "units of measure",
		SQL: `SELECT '', u.code, u.name, u.retired FROM (SELECT code, name, false AS retired FROM ref.unit_of_measure
				UNION ALL SELECT code, name, retired_at IS NOT NULL FROM materials.unit_of_measure WHERE removed_at IS NULL) u
			WHERE (starts_with(u.code, upper($5)) OR lower(u.name) LIKE lower($4)) AND u.code > $6 ORDER BY u.code LIMIT $7`})
}
