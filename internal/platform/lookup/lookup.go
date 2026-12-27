// Package lookup is the shape of a pick list entry and of a context's
// provider of one kind (ADR-0087), and the one reading of a page every
// provider shares: the entries whose code or name starts with the prefix,
// whatever the case, in the byte order of their codes (the C collation),
// those after Query.After, at most Query.Limit. A provider reading a
// table reads its page with Rows; one that holds its list whole (a
// configuration document, a fixed code list) cuts it with Page. No
// context pages, orders or matches a prefix another way.
package lookup

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Entry is one line of a pick list: the code and the name of a record,
// its id where a form sends an id, and whether it is inactive.
type Entry struct {
	ID       string
	Code     string
	Name     string
	Inactive bool
}

// Query is what a pick list is asked for. Company "" = tenant-wide; After
// = last code of the previous page.
type Query struct {
	Company string
	Prefix  string
	After   string
	Limit   int
}

// Provider answers one kind's pick list inside the request's unit of work.
type Provider func(ctx context.Context, q Query) ([]Entry, error)

// NeedsCompany is the refusal of a list kept per company that was asked
// for without one (422 lookup.company_required on legal_entity_id): the
// operation's before a provider is asked, and Rows' own for a provider
// called another way.
func NeedsCompany() *problem.Problem {
	return problem.Invalid("lookup.company_required", "legal_entity_id", "this pick list is kept per company: name the legal entity")
}

// NoCompany is the refusal of a company that is none of the tenant's, or
// none the caller may act in (422 request.reference_not_found on
// legal_entity_id), which says the same of both.
func NoCompany() *problem.Problem {
	return problem.ReferenceNotFound("legal_entity_id", "legal entity", "no legal entity with this id that you can access")
}
