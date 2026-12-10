package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Region is a part of a page htmx replaces (ADR-0052 §8): its ID is the
// target a form's hx-target names. With Swap it is the part of an answer
// htmx puts elsewhere, out of band ("innerHTML:#invoice-buttons"). It has
// no box of its own: its content lies in the layout around it.
type Region struct {
	ID   string
	Swap string
	Body templ.Component
}

// Render draws the region.
func (r Region) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, r.view()) }

func (r Region) attrs() templ.Attributes {
	a := class("erp-region")
	if r.ID != "" {
		a["id"] = r.ID
	}
	if r.Swap != "" {
		a["hx-swap-oob"] = r.Swap
	}
	return a
}
