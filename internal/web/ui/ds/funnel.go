package ds

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"
)

// Funnel shows how many of a whole reach each step of a process, in the
// process's order (cases through ordering, receipt, invoice and payment):
// a bar per step centred under the one before, as wide as its count
// against the largest, with its value and its share of the first step
// written beside it.
type Funnel struct {
	Title, Sub Msg
	Category   Msg // what the steps are: "Activity"
	Series     Msg // what is counted: "Cases"
	Share      Msg // the table's column of each step's share of the first: "Of the first step"
	Steps      []Datum
	Span       int
}

// The funnel's geometry: the steps' names, the bars, then the values.
const (
	funnelW        = 640
	funnelName     = 168 // the room before the bars for the steps' names
	funnelBars     = 360 // the bars' room
	funnelRow      = 36
	funnelBar      = 26
	funnelNameChar = 22 // the characters a step's name keeps
)

// Render draws the funnel; without a step, nothing.
func (f Funnel) Render(ctx context.Context, w io.Writer) error {
	if len(f.Steps) == 0 {
		return nil
	}
	return draw(ctx, w, figure(f.Span, f.Title, f.Sub, plot(f.svg), f.table(ctx)))
}

// largest is the largest step's value: the bars' full width.
func (f Funnel) largest() int64 {
	var most int64
	for _, s := range f.Steps {
		most = max(most, s.Value)
	}
	return most
}

// svg draws a bar per step, and between two bars the band that narrows
// from one to the next.
func (f Funnel) svg(ctx context.Context, b *strings.Builder) {
	most, first := f.largest(), f.Steps[0].Value
	centre := funnelName + funnelBars/2
	openSVG(ctx, b, funnelW, plotTop+funnelRow*len(f.Steps), f.Title)
	prev := 0
	for i, s := range f.Steps {
		width := max(2, share(s.Value, most, funnelBars))
		y := plotTop + funnelRow*i
		if i > 0 {
			fmt.Fprintf(b, `<path class="erp-area c1" d="M%d,%dL%d,%dL%d,%dL%d,%dZ"/>`,
				centre-prev/2, y-funnelRow+funnelBar, centre+prev/2, y-funnelRow+funnelBar, centre+width/2, y, centre-width/2, y)
		}
		prev = width
		says := s.point().exact(ctx)
		if first > 0 {
			says += " · " + percent(ctx, s.Value, first)
		}
		openMark(b, s.Label, says)
		fmt.Fprintf(b, `<rect class="c1" x="%d" y="%d" width="%d" height="%d" rx="2"/></g>`, centre-width/2, y, width, funnelBar)
		fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d" text-anchor="end">%s</text>`, funnelName-12, y+funnelBar/2+labelDrop,
			templ.EscapeString(clip(s.Label, funnelNameChar)))
		fmt.Fprintf(b, `<text class="erp-chart-value" x="%d" y="%d">%s</text>`, funnelName+funnelBars+12, y+funnelBar/2+labelDrop, templ.EscapeString(says))
	}
	b.WriteString(`</svg>`)
}

// table is every step with its value and its share of the first step.
func (f Funnel) table(ctx context.Context) Table {
	t := valueTable(ctx, f.Title, f.Category, f.Series, f.Steps, Msg{}, 0)
	if f.Share.Empty() || f.Steps[0].Value <= 0 {
		return t
	}
	t.Columns = append(t.Columns, Column{Label: f.Share, Numeric: true})
	for i, s := range f.Steps {
		t.Rows[i].Cells = append(t.Rows[i].Cells, Raw(percent(ctx, s.Value, f.Steps[0].Value)))
	}
	return t
}

// funnelExhibit is the gallery's entry: purchase-to-pay cases by step.
func funnelExhibit() Exhibit {
	return Exhibit{"Funnel", Funnel{Title: Raw("Cases by step"), Sub: Raw("Purchase to pay, 2026-12"), Category: Raw("Activity"), Series: Raw("Cases"),
		Share: Raw("Of the first step"), Steps: []Datum{{Label: "Order created", Value: 1_240}, {Label: "Goods received", Value: 1_102},
			{Label: "Invoice posted", Value: 968}, {Label: "Payment released", Value: 812}}, Span: 12}}
}
