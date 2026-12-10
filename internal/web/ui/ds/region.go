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
// ("innerHTML:#entry-totals"). Row lays its content out as a row of
// actions.
type Region struct {
	ID   string
	Live bool
	Swap string
	Row  bool
	Body templ.Component
}

// Render draws the region.
func (r Region) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, r.view()) }

func (r Region) attrs() templ.Attributes {
	a := templ.Attributes{}
	if r.Row {
		a = class("erp-row")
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
// change, a row of actions, and a part sent out of band.
func regionExhibit() Exhibit {
	return Exhibit{"Region", Group(
		Region{ID: "gallery-totals", Live: true, Body: Facts{Rows: true, Items: []Fact{{Label: Raw("Debits"), Value: Money("12.00", "AED")}}}},
		Region{ID: "gallery-actions", Row: true, Body: Group(Button{Label: Raw("Park entry"), Submit: true}, Button{Label: Raw("Add line"), Kind: Subtle})},
		Region{Swap: "innerHTML:#gallery-totals", Body: Raw("Sent beside another part.")}, Region{})}
}
