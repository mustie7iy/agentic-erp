package tenancy

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupLegalEntities is the companies the caller may act in by code, for
// the forms that name one (ADR-0087); the one asked for alone when the
// query names a company. One that is not active is marked inactive.
func LookupLegalEntities(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "legal entities", Company: lookup.CompanyOptional,
		SQL: `SELECT id::text, code, name, status <> 'active' FROM tenancy.legal_entity
			WHERE ($1 OR id = ANY($2)) AND ($3::uuid IS NULL OR id = $3) AND (code ^@ upper($5) OR lower(name) LIKE lower($4))
				AND code COLLATE "C" > $6 ORDER BY code COLLATE "C" LIMIT $7`})
}

// LookupOrgUnits is the pick list of a company's organisational units of
// one kind other than storage locations (plant, purchasing_org,
// sales_org) by code; one that is not active is marked inactive. Storage
// locations have a list of their own, which is the one given for that
// kind: their codes repeat from plant to plant.
func LookupOrgUnits(kind string) lookup.Provider {
	if kind == "storage_location" {
		return LookupStorageLocations
	}
	return func(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
		return lookup.Rows(ctx, q, lookup.Select{Kind: "organisational units", Company: lookup.CompanyRequired, Args: []any{kind},
			SQL: `SELECT id::text, code, name, status <> 'active' FROM tenancy.org_unit
				WHERE kind = $8 AND legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND (code ^@ upper($5) OR lower(name) LIKE lower($4))
					AND code COLLATE "C" > $6 ORDER BY code COLLATE "C" LIMIT $7`})
	}
}

// LookupStorageLocations is a company's storage locations. A location's
// code is unique in its plant only (000413), so the entry's code is the
// plant's and the location's (P100/FG01): unique in the company, and a
// plant's locations share a prefix. The prefix is compared with that
// code, with the location's own and with its name. A location that is not
// active, or whose plant is not, is marked inactive.
func LookupStorageLocations(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "storage locations", Company: lookup.CompanyRequired,
		SQL: `SELECT l.id, l.code, l.name, l.inactive FROM (SELECT s.id::text AS id, coalesce(p.code || '/', '') || s.code AS code, s.code AS own, s.name,
					s.status <> 'active' OR coalesce(p.status <> 'active', false) AS inactive
				FROM tenancy.org_unit s LEFT JOIN tenancy.org_unit p ON p.tenant_id = s.tenant_id AND p.id = s.parent_id
				WHERE s.kind = 'storage_location' AND s.legal_entity_id = $3 AND ($1 OR $3 = ANY($2))) l
			WHERE (l.code ^@ upper($5) OR l.own ^@ upper($5) OR lower(l.name) LIKE lower($4)) AND l.code COLLATE "C" > $6
			ORDER BY l.code COLLATE "C" LIMIT $7`})
}
