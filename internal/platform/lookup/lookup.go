// Package lookup is the shape of a pick list entry and of a context's provider of one kind (ADR-0087).
package lookup

import "context"

type Entry struct {
	ID       string
	Code     string
	Name     string
	Inactive bool
}

type Query struct {
	Company string
	Prefix  string
	After   string
	Limit   int
} // Company "" = tenant-wide; After = last code of the previous page

type Provider func(ctx context.Context, q Query) ([]Entry, error)
