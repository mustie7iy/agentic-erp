// Package lookup is the shape of a pick list entry and of a context's provider of one kind (ADR-0087).
package lookup

import "context"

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
