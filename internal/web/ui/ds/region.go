package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Region is a part of a page the server sends again on its own (htmx
// swaps it in; without script the whole page is sent, so it is never the
// only way to see what it holds). ID names it for the swap. Live has a
// screen reader say its content when it changes (running totals). Swap
// sends it beside another fragment to replace what it names, out of band
// ("innerHTML:#entry-totals"). It is also what a link on the page goes to
// (a statement's line, "#line-3"). Row lays its content out as a row of
// actions, Stack one part under another; without either it has no layout
// of its own.
type Region struct {
	ID    string
	Live  bool
	Swap  string
	Row   bool
	Stack bool
	Body  templ.Component
}

// Render draws the region.
func (r Region) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, r.view()) }

func (r Region) attrs() templ.Attributes {
	a := templ.Attributes{}
	switch {
	case r.Row:
		a = class("erp-row")
	case r.Stack:
		a = class("erp-stack")
	}
	if r.ID != "" {
		a["id"] = r.ID
	}
	if r.Live {
		a["aria-live"] = "polite"
	}
	if r.Swap != "" {
		a["hx-swap-oob"] = r.Swap
	}
	return a
}

// regionExhibit is the gallery's entry: running totals said when they
// change, a row of actions, a part a link on the page goes to, and a part
// sent out of band.
func regionExhibit() Exhibit {
	return Exhibit{"Region", Group(
		Region{ID: "gallery-totals", Live: true, Body: Facts{Rows: true, Items: []Fact{{Label: Raw("Debits"), Value: Money("12.00", "AED")}}}},
		Region{ID: "gallery-actions", Row: true, Body: Group(Button{Label: Raw("Park entry"), Submit: true}, Button{Label: Raw("Add line"), Kind: Subtle})},
		Region{ID: "gallery-line", Stack: true, Body: Group(Raw("A link on the page goes here."), Tag{Label: Raw("Line 3")})},
		Region{Swap: "innerHTML:#gallery-totals", Body: Raw("Sent beside another part.")}, Region{})}
}
