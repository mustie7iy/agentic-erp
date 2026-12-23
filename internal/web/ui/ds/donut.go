package ds

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"
)

// Donut shows how a whole divides into a few parts (spend on and off
// contract): a ring cut into a segment per part, the whole in its middle,
// and a legend naming each part with its value and share, so that the
// colour is never the only thing that tells the parts apart. More than
// five parts are a Treemap or a bar chart (ADR-0085: donut allowed on
// 11 Dec 2026 for a few parts).
type Donut struct {
	Title, Sub Msg
	Category   Msg // what the parts are: "Contract"
	Series     Msg // what is measured, written under the whole: "Spend"
	Share      Msg // the table's column of each part's share: "Share"
	Items      []Datum
	// Whole is the whole the parts divide, in whole units, when the screen
	// was given it (the API's total): written in the middle and the base
	// of every share. At or below zero, the parts above zero added up.
	Whole int64
	Span  int
}

// The donut's geometry: the ring at the start, the legend after it. The
// ring is drawn as dashes along a circle whose length is set to 1000, so
// a segment's length is its share in thousandths: no angle is computed.
const (
	donutW, donutH      = 640, 240
	donutX, donutY      = 120, 120
	donutR, donutStroke = 84, 32
	donutRound          = 1000 // the circle's length in the units of its dashes
	donutCut            = 4    // the gap between two segments, in those units
	donutLegend         = 252  // where the legend starts
	donutRow            = 24   // a legend row's height
	donutSwatch         = 12
)

// Render draws the donut; without a part above zero, nothing.
func (d Donut) Render(ctx context.Context, w io.Writer) error {
	values := make([]int64, len(d.Items))
	for i, it := range d.Items {
		values[i] = it.Value
	}
	if total(values...) == 0 {
		return nil
	}
	return draw(ctx, w, figure(d.Span, d.Title, d.Sub, plot(d.svg), valueTable(ctx, d.Title, d.Category, d.Series, d.Items, d.Share, d.Whole)))
}

// height is the drawing's height: the ring's, or the legend's when it has
// more rows than the ring is tall.
func (d Donut) height() int { return max(donutH, 2*plotTop+donutRow*len(d.Items)) }

// svg draws the ring's segments clockwise from the top, the whole in its
// middle and the legend beside it.
func (d Donut) svg(ctx context.Context, b *strings.Builder) {
	values := make([]int64, len(d.Items))
	for i, it := range d.Items {
		values[i] = it.Value
	}
	all := total(values...)
	if d.Whole > 0 {
		all = d.Whole
	}
	openSVG(ctx, b, donutW, d.height(), d.Title)
	fmt.Fprintf(b, `<circle class="erp-track" cx="%d" cy="%d" r="%d" stroke-width="%d"/>`, donutX, donutY, donutR, donutStroke)
	at := 0
	for i, it := range d.Items {
		length := share(it.Value, all, donutRound)
		color := fill("", i)
		says := it.point().exact(ctx) + " · " + percent(ctx, it.Value, all)
		if length > 0 {
			openMark(b, it.Label, says)
			fmt.Fprintf(b, `<circle class="erp-ring %s" cx="%d" cy="%d" r="%d" stroke-width="%d" pathLength="%d" stroke-dasharray="%d %d" stroke-dashoffset="%d" transform="rotate(-90 %d %d)"/></g>`,
				strings.Replace(color, "c", "s", 1), donutX, donutY, donutR, donutStroke, donutRound, max(1, length-donutCut), donutRound, -at, donutX, donutY)
		}
		at += length
		y := plotTop + donutRow*i
		fmt.Fprintf(b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="2"/>`, color, donutLegend, y+4, donutSwatch, donutSwatch)
		fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d">%s <tspan class="erp-chart-value">%s</tspan> %s</text>`, donutLegend+donutSwatch+8, y+15,
			templ.EscapeString(clip(it.Label, 28)), templ.EscapeString(it.point().exact(ctx)), templ.EscapeString(percent(ctx, it.Value, all)))
	}
	fmt.Fprintf(b, `<text class="erp-chart-value" x="%d" y="%d" text-anchor="middle">%s</text><text x="%d" y="%d" text-anchor="middle">%s</text>`,
		donutX, donutY, Compact(all), donutX, donutY+16, templ.EscapeString(clip(d.Series.String(ctx), 14)))
	b.WriteString(`</svg>`)
}

// donutExhibit is the gallery's entry: a year's spend on and off contract.
func donutExhibit() Exhibit {
	return Exhibit{"Donut", Donut{Title: Raw("Spend on and off contract"), Sub: Raw("2026, AED"), Category: Raw("Contract"), Series: Raw("Spend"),
		Share: Raw("Share, %"), Items: []Datum{{Label: "On contract", Value: 2_318_400, Exact: Money("2318400.00", "AED")},
			{Label: "Off contract", Value: 702_900, Exact: Money("702900.50", "AED")}}, Span: 6}}
}
