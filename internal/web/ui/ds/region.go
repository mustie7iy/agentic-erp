package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Region is a part of a page with an id: what a link on the page goes to
// (a statement's line, "#line-3") or what htmx replaces with the server's
// answer (a search's filter and results). Its content stands one under
// another.
type Region struct {
	ID   string
	Body templ.Component
}

// Render draws the region.
func (r Region) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, r.view()) }
