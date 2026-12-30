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
// its id where a form sends an id, and whether it is inactive. Country,
// Region and Default are a tax number scheme's (ADR-0088): the country
// that issues the number, its region when that does, and whether a form
// offers it first in its country; every other kind leaves them zero.
type Entry struct {
	ID       string
	Code     string
	Name     string
	Inactive bool
	Country  string
	Region   string
	Default  bool
}

// Query is what a pick list is asked for. Company "" = tenant-wide; After
// = last code of the previous page. Group is the consolidation group's
// code for a kind kept per group, which no other kind reads; Country
// narrows the tax number schemes to a country's and is read by no other.
type Query struct {
	Company string
	Group   string
	Country string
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

// NeedsGroup is the refusal of a list kept per consolidation group that
// was asked for without one (422 lookup.group_required on group_code).
func NeedsGroup() *problem.Problem {
	return problem.Invalid("lookup.group_required", "group_code", "this pick list is kept per consolidation group: name the group")
}

// NoGroup is the refusal of a group the active configuration does not
// have, or one whose companies the caller may not all act in (422
// request.reference_not_found on group_code), which says the same of
// both. problem.ReferenceNotFound's detail speaks of an id; a group is
// named by its code, so the detail is given here.
func NoGroup() *problem.Problem {
	return problem.MissingReference("No consolidation group with this code.",
		problem.FieldError{Field: "group_code", Code: "not_found", Message: "no consolidation group with this code that you can access"})
}
