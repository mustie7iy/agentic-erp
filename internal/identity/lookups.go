package identity

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/modelalias"
)

// LookupRoles is the tenant's roles by code, for the forms that name one
// (ADR-0087): a role that is not active is marked inactive. A role's code
// keeps its case, so its prefix is compared whatever the case.
func LookupRoles(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "roles",
		SQL: `SELECT id::text, code, name, status <> 'active' FROM identity.role
			WHERE (lower(code) LIKE lower($4) OR lower(name) LIKE lower($4))`})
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
			WHERE (u.id LIKE lower($4) OR lower(u.name) LIKE lower($4))`})
}

// LookupModelAliases is the model aliases an agent's profile may name:
// the list a profile's model is checked against (modelalias.Aliases,
// 422 identity.unknown_model_alias), the same for every tenant, since
// the tenant's AI policy routes every alias and can switch none off
// (ADR-0036). An alias has no name of its own, so its code is shown.
func LookupModelAliases(_ context.Context, q lookup.Query) ([]lookup.Entry, error) {
	all := make([]lookup.Entry, len(modelalias.Aliases))
	for i, alias := range modelalias.Aliases {
		all[i] = lookup.Entry{Code: alias, Name: alias}
	}
	return lookup.Page(all, q), nil
}
