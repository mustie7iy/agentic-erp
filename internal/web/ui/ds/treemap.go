package ds

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/a-h/templ"
)

// Treemap shows the parts of a whole when there are too many for a bar
// each to be read (the suppliers that make up a year's spend): a
// rectangle per part, its area its share, the largest first; a part
// large enough says its name and value, every one says them in its
// tooltip and the table, with its share of the whole.
type Treemap struct {
	Title, Sub Msg
	Category   Msg // what the parts are: "Supplier"
	Series     Msg // what is measured: "Spend"
	Share      Msg // the table's column of each part's share: "Share"
	Items      []Datum
	// Whole is the whole the shares are of, in whole units, when the
	// screen was given it (the API's total, of which the parts may be only
	// the largest): at or below zero, the parts above zero added up.
	Whole int64
	Span  int
}

// The treemap's geometry.
const (
	treemapW, treemapH  = 640, 280
	treemapGap          = 2  // between the rectangles
	treemapLabelW       = 64 // the least width of a labelled rectangle
	treemapLabelH       = 36 // and its least height
	treemapCharW        = 7  // the room a character of a label takes
	treemapPad, treemap = 8, 16
)

// Render draws the treemap; without a part above zero, nothing.
func (t Treemap) Render(ctx context.Context, w io.Writer) error {
	if len(t.drawn()) == 0 {
		return nil
	}
	return draw(ctx, w, figure(t.Span, t.Title, t.Sub, plot(t.svg), valueTable(ctx, t.Title, t.Category, t.Series, t.Items, t.Share, t.Whole)))
}

// drawn are the places of the parts above zero, the largest first (in
// the order given among equals).
func (t Treemap) drawn() []int {
	var out []int
	for i, d := range t.Items {
		if d.Value > 0 {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Compare(t.Items[b].Value, t.Items[a].Value) })
	return out
}

// rect is a rectangle of the plot.
type rect struct{ x, y, w, h int }

// split lays the parts out in the rectangle: one fills it; more are cut
// in two groups of sums as near each other as they come, the rectangle
// cut across its longer side in their proportion, and each group laid out
// in its part (a binary treemap: no part thinner than it need be).
func split(values []int64, r rect, out []rect) []rect {
	if len(values) == 1 {
		return append(out, r)
	}
	all := total(values...)
	cut, sum := 1, values[0]
	for cut < len(values)-1 && total(sum, values[cut]) <= all/2 {
		sum = total(sum, values[cut])
		cut++
	}
	a, b := r, r
	if r.w >= r.h {
		a.w = share(sum, all, r.w)
		b.x, b.w = r.x+a.w, r.w-a.w
	} else {
		a.h = share(sum, all, r.h)
		b.y, b.h = r.y+a.h, r.h-a.h
	}
	return split(values[cut:], b, split(values[:cut], a, out))
}

// svg draws a rectangle per part above zero.
func (t Treemap) svg(ctx context.Context, b *strings.Builder) {
	order := t.drawn()
	values := make([]int64, len(order))
	for i, at := range order {
		values[i] = t.Items[at].Value
	}
	all := total(values...)
	if t.Whole > 0 {
		all = t.Whole
	}
	openSVG(ctx, b, treemapW, treemapH, t.Title)
	for rank, r := range split(values, rect{w: treemapW, h: treemapH}, nil) {
		d := t.Items[order[rank]]
		color := fill("", rank)
		says := d.point().exact(ctx)
		if !t.Share.Empty() {
			says += " · " + percent(ctx, d.Value, all)
		}
		openMark(b, d.Label, says)
		fmt.Fprintf(b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="2"/></g>`, color, r.x, r.y, max(1, r.w-treemapGap), max(1, r.h-treemapGap))
		if r.w >= treemapLabelW && r.h >= treemapLabelH {
			fmt.Fprintf(b, `<text class="%s" x="%d" y="%d">%s<tspan x="%d" dy="%d">%s</tspan></text>`, ink(color), r.x+treemapPad, r.y+treemap+treemapPad/2,
				templ.EscapeString(clip(d.Label, (r.w-2*treemapPad)/treemapCharW)), r.x+treemapPad, treemap, Compact(d.Value))
		}
	}
	b.WriteString(`</svg>`)
}

// treemapExhibit is the gallery's entry: a year's spend by supplier.
func treemapExhibit() Exhibit {
	spend := []Datum{{Label: "Gulf Steel Trading", Value: 1_284_330, Exact: Money("1284330.00", "AED")}, {Label: "Emirates Packaging", Value: 642_000},
		{Label: "Al Noor Logistics", Value: 418_250}, {Label: "Desert Chemicals", Value: 305_900}, {Label: "Harbour Freight", Value: 188_400},
		{Label: "Oasis Office Supply", Value: 96_120}, {Label: "Falcon IT Services", Value: 64_800}, {Label: "Palm Catering", Value: 21_500},
		{Label: "Credit only supplier", Value: -4_200}}
	return Exhibit{"Treemap", Treemap{Title: Raw("Spend by supplier"), Sub: Raw("2026, AED"), Category: Raw("Supplier"), Series: Raw("Spend"),
		Share: Raw("Share, %"), Items: spend, Span: 12}}
}
