package lookup

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// CompanyUse says what a kind makes of Query.Company.
type CompanyUse int

const (
	// TenantWide is a kind of the tenant's own: Company is not read.
	TenantWide CompanyUse = iota
	// CompanyOptional is a tenant's kind a company narrows.
	CompanyOptional
	// CompanyRequired is a kind whose codes are a company's: without one
	// two entries could carry the same code, and a page that ends between
	// them would lose the second (After is a code).
	CompanyRequired
)

// Select is one kind's query, the owning context's constant text. It
// yields id (text, empty where the kind has none), code, name and inactive,
// in code order, and reads these parameters:
//
//	$1 boolean  the caller may act in every company
//	$2 uuid[]   the companies the caller may act in otherwise
//	$3 uuid     Query.Company, null without one
//	$4 text     Query.Prefix as a LIKE pattern, its wildcards escaped: lower(x) LIKE lower($4)
//	$5 text     Query.Prefix as given: x ^@ upper($5) on a column kept in capitals
//	$6 text     Query.After
//	$7 integer  Query.Limit
//	$8 …        Args
//
// A kind that is not TenantWide shows only companies the caller may act
// in, as its own list does: ($1 OR $3 = ANY($2)).
//
// lower(x) LIKE cannot be an index condition under row-level security
// (neither lower nor LIKE is leakproof, so PostgreSQL applies them only
// after the tenant's policy); the starts-with operator ^@ on a plain
// column can, with an index in the C collation or with text_pattern_ops.
// A kind whose code and name are both kept in such a column finds its
// prefix through indexes and reads only what matches; any other reads
// the tenant's (the company's) rows of the kind in code order until the
// page is full (ADR-0087, As built).
type Select struct {
	Kind    string
	Company CompanyUse
	SQL     string
	Args    []any
}

// typed gives every shared parameter its type, so a query that leaves one
// out (a tenant-wide kind reads no company) still prepares.
const typed = `WITH lookup_parameters AS (SELECT $1::boolean, $2::uuid[], $3::uuid, $4::text, $5::text, $6::text, $7::integer) `

// Pattern is prefix as a LIKE pattern: its wildcards escaped, then %.
func Pattern(prefix string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
}

// Rows answers q with s in the request's transaction. A query that
// planned for a cached generic statement could not use the prefix, so it
// is planned per call, as the listings are (pagination.PlanPerCall).
func Rows(ctx context.Context, q Query, s Select) ([]Entry, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, fmt.Errorf("lookup: %s: %w", s.Kind, err)
	}
	access, company, err := companies(ctx, q, s)
	if err != nil {
		return nil, err
	}
	args := append([]any{pagination.PlanPerCall, access.All, access.IDs, company, Pattern(q.Prefix), q.Prefix, q.After, max(q.Limit, 0)}, s.Args...)
	rows, _ := tx.Query(ctx, typed+s.SQL, args...)
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) {
		var e Entry
		err := r.Scan(&e.ID, &e.Code, &e.Name, &e.Inactive)
		return e, err //nolint:wrapcheck // CollectRows' error is wrapped below, once
	})
	if err != nil {
		return nil, fmt.Errorf("lookup: %s: %w", s.Kind, err)
	}
	return entries, nil
}

// companies is the caller's company access and the query's company for
// the kind: none of either for a tenant-wide kind.
func companies(ctx context.Context, q Query, s Select) (authz.Access, *uuid.UUID, error) {
	if s.Company == TenantWide {
		return authz.Access{All: true}, nil, nil
	}
	if q.Company == "" && s.Company == CompanyRequired {
		return authz.Access{}, nil, problem.BadRequest("request.invalid_parameter", "The pick list of "+s.Kind+" is a company's: company is required.",
			problem.FieldError{Field: "company", Code: "required", Message: "the id of a legal entity"})
	}
	var company *uuid.UUID
	if q.Company != "" {
		id, err := uuid.Parse(q.Company)
		if err != nil {
			return authz.Access{}, nil, problem.BadRequest("request.invalid_parameter", "company is the id of a legal entity.",
				problem.FieldError{Field: "company", Code: "invalid", Message: "the id of a legal entity"})
		}
		company = &id
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return authz.Access{}, nil, fmt.Errorf("lookup: %s: %w", s.Kind, err)
	}
	return access, company, nil
}

// Filter answers q from a kind held in memory (a list of the
// configuration document): the entries whose code or name starts with
// the prefix, whatever the case, after After, in code order, Limit at
// most. Company is the caller's to apply before.
func Filter(entries []Entry, q Query) []Entry {
	prefix := strings.ToLower(q.Prefix)
	out := []Entry{}
	for _, e := range entries {
		if e.Code > q.After && (strings.HasPrefix(strings.ToLower(e.Code), prefix) || strings.HasPrefix(strings.ToLower(e.Name), prefix)) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Code, b.Code) })
	return out[:min(len(out), max(q.Limit, 0))]
}
