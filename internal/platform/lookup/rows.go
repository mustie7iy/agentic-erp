package lookup

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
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
// yields id (text, empty where the kind has none), code, name and inactive
// of every entry the prefix and the caller's companies leave, each code
// once, in no order: Rows reads the page after Query.After from it, in the
// byte order of the code, which the operation pages by, so no kind can
// order its list another way. It reads these parameters:
//
//	$1 boolean  the caller may act in every company
//	$2 uuid[]   the companies the caller may act in otherwise
//	$3 uuid     Query.Company, null without one
//	$4 text     Query.Prefix as a LIKE pattern, its wildcards escaped: lower(x) LIKE lower($4)
//	$5 text     Query.Prefix as given: x ^@ upper($5) on a column kept in capitals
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
// prefix through indexes and reads only what matches, and one with an
// index on the code in the C collation reads a page in its order; any
// other reads the tenant's (the company's) rows of the kind and sorts
// them (ADR-0087, As built).
type Select struct {
	Kind    string
	Company CompanyUse
	SQL     string
	Args    []any
}

// typed gives every shared parameter its type, so a query that leaves one
// out (a tenant-wide kind reads no company) still prepares.
const typed = `WITH lookup_parameters AS (SELECT $1::boolean, $2::uuid[], $3::uuid, $4::text, $5::text, $6::text, $7::integer) `

// pagedFrom and pagedBy, around a kind's query, read a page of a kind's entries: those after the cursor ($6), in
// the byte order of the code, at most the limit ($7). The C collation for
// both, whatever the database's: the cursor is compared as the list is
// ordered, or a page would skip or repeat entries.
const (
	pagedFrom = `SELECT k.id, k.code, k.name, k.inactive FROM (`
	pagedBy   = `) AS k (id, code, name, inactive) WHERE k.code COLLATE "C" > $6 ORDER BY k.code COLLATE "C" LIMIT $7`
)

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
	rows, _ := tx.Query(ctx, typed+pagedFrom+s.SQL+pagedBy, args...)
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
		return authz.Access{}, nil, NeedsCompany()
	}
	var company *uuid.UUID
	if q.Company != "" {
		id, err := uuid.Parse(q.Company)
		if err != nil {
			return authz.Access{}, nil, NoCompany()
		}
		company = &id
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return authz.Access{}, nil, fmt.Errorf("lookup: %s: %w", s.Kind, err)
	}
	return access, company, nil
}

// Distinct is a query of the distinct values of a column, in a column
// named value: the constant text of the context that owns the table.
// from is the table with its alias ("partner.tax_identifier t"), column
// the column with it ("t.scheme") and where a further condition on the
// rows, "" for none. It suits a column holding a handful of values in
// many rows (a tax number's scheme, a description's language): each
// value is found by one probe of an index led by the tenant and the
// column, the next value after the last found, where SELECT DISTINCT
// reads every row. The comparison is the column's own, in the
// database's collation, which an index on the plain column serves and
// which is leakproof, so it is an index condition under row-level
// security. The values come in no order a list could be paged by: Rows,
// or Page, orders them.
func Distinct(column, from, where string) string {
	and := ""
	if where != "" {
		and = " AND " + where
		where = " WHERE " + where
	}
	return `WITH RECURSIVE distinct_values(value) AS ((SELECT ` + column + ` FROM ` + from + where + ` ORDER BY 1 LIMIT 1)
		UNION ALL SELECT (SELECT ` + column + ` FROM ` + from + ` WHERE ` + column + ` > lookup_found.value` + and + ` ORDER BY 1 LIMIT 1)
			FROM distinct_values lookup_found WHERE lookup_found.value IS NOT NULL)
		SELECT value FROM distinct_values WHERE value IS NOT NULL`
}
