package identity

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupRoles is the tenant's roles by code, for the forms that name one
// (ADR-0087): a role that is not active is marked inactive. A role's code
// keeps its case, so its prefix is compared whatever the case.
func LookupRoles(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "roles",
		SQL: `SELECT id::text, code, name, status <> 'active' FROM identity.role
			WHERE (lower(code) LIKE lower($4) OR lower(name) LIKE lower($4)) AND code COLLATE "C" > $6 ORDER BY code COLLATE "C" LIMIT $7`})
}

// LookupUsers is the tenant's people (human principals) by name. A person
// has no code of the tenant's: the entry's code is the id, which is what
// a form sends, and the list is in id order (the order they were added).
// The e-mail address is neither shown nor searched, so the list cannot be
// used to find out whose address exists. A person who is blocked or
// deprovisioned is marked inactive.
func LookupUsers(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "users",
		SQL: `SELECT u.id, u.id, u.name, u.inactive FROM (SELECT id::text AS id, display_name AS name, status <> 'active' AS inactive
				FROM identity.principal WHERE kind = 'human') u
			WHERE (u.id LIKE lower($4) OR lower(u.name) LIKE lower($4)) AND u.id COLLATE "C" > $6 ORDER BY u.id COLLATE "C" LIMIT $7`})
}
