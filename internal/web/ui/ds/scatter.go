package ds

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"
)

// ScatterPoint is one thing a scatter chart places by two measures.
type ScatterPoint struct {
	Label  string
	X, Y   int64  // whole units, either side of zero
	ExactX Amount // without a value, the whole number
	ExactY Amount
}

// Scatter places each thing by two measures (a customer by its net
// revenue across and its margin up), to show how they go together and
// which stand apart: a dot per point on two value axes, each with its
// zero line; the tooltip and the table name each point and say both.
type Scatter struct {
	Title, Sub Msg
	Category   Msg // what the points are: "Customer"
	X, Y       Msg // the measures: "Net revenue", "Margin"
	Points     []ScatterPoint
	Span       int
}

// The scatter chart's geometry.
const (
	scatterW, scatterH = 640, 300
	scatterStart       = 60 // the room for the value axis's labels
	scatterEnd         = 16
	scatterBottom      = 40 // the room for the other axis's labels and name
	scatterDot         = 5
)

// Render draws the chart; without a point, nothing.
func (c Scatter) Render(ctx context.Context, w io.Writer) error {
	if len(c.Points) == 0 {
		return nil
	}
	return draw(ctx, w, figure(c.Span, c.Title, c.Sub, plot(c.svg), c.table()))
}

// offset is how far v stands from the axis's lowest step, in whole units
// of size.
func (a signedAxis) offset(v int64, size int) int {
	v = max(-signedLimit, min(signedLimit, v))
	low := a.step * int64(a.down)
	return share(v+low, a.step*int64(a.up+a.down), size)
}

// axes are the chart's two axes: across, and up.
func (c Scatter) axes() (across, up signedAxis) {
	xs, ys := make([]SignedPoint, len(c.Points)), make([]SignedPoint, len(c.Points))
	for i, p := range c.Points {
		xs[i], ys[i] = SignedPoint{Value: p.X}, SignedPoint{Value: p.Y}
	}
	return axisOf(xs), axisOf(ys)
}

// svg draws both axes' grids, each zero line stronger, then a dot per
// point.
func (c Scatter) svg(ctx context.Context, b *strings.Builder) {
	across, up := c.axes()
	width, height := scatterW-scatterStart-scatterEnd, scatterH-plotTop-scatterBottom
	bottom := plotTop + height
	openSVG(ctx, b, scatterW, scatterH, c.Title)
	for i := -up.down; i <= up.up; i++ {
		y := bottom - up.offset(up.step*int64(i), height)
		fmt.Fprintf(b, `<line class="%s" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d" text-anchor="end">%s</text>`,
			gridClass(i), scatterStart, scatterW-scatterEnd, y, y, scatterStart-8, y+labelDrop, Compact(up.step*int64(i)))
	}
	for i := -across.down; i <= across.up; i++ {
		x := scatterStart + across.offset(across.step*int64(i), width)
		fmt.Fprintf(b, `<line class="%s" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d" text-anchor="middle">%s</text>`,
			gridClass(i), x, x, plotTop, bottom, x, bottom+16, Compact(across.step*int64(i)))
	}
	fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d" text-anchor="end">%s</text><text class="erp-chart-name" x="%d" y="%d">%s</text>`,
		scatterW-scatterEnd, scatterH-4, templ.EscapeString(c.X.String(ctx)), scatterStart+4, plotTop+4, templ.EscapeString(c.Y.String(ctx)))
	for _, p := range c.Points {
		x, y := scatterStart+across.offset(p.X, width), bottom-up.offset(p.Y, height)
		openMark(b, p.Label, c.X.String(ctx)+" "+SignedPoint{Value: p.X, Exact: p.ExactX}.exact(ctx)+" · "+c.Y.String(ctx)+" "+
			SignedPoint{Value: p.Y, Exact: p.ExactY}.exact(ctx))
		fmt.Fprintf(b, `<circle class="erp-dot c1" cx="%d" cy="%d" r="%d"/></g>`, x, y, scatterDot)
	}
	b.WriteString(`</svg>`)
}

// gridClass is a grid line's class: the zero line is the baseline.
func gridClass(step int) string {
	if step == 0 {
		return "erp-baseline"
	}
	return "erp-grid"
}

// table is every point with both its measures.
func (c Scatter) table() Table {
	t := Table{Caption: c.Title, Density: "compact", Columns: []Column{{Label: c.Category}, {Label: c.X, Numeric: true}, {Label: c.Y, Numeric: true}}}
	for _, p := range c.Points {
		t.Rows = append(t.Rows, Row{Cells: []templ.Component{Raw(p.Label), SignedPoint{Value: p.X, Exact: p.ExactX}.cell(),
			SignedPoint{Value: p.Y, Exact: p.ExactY}.cell()}})
	}
	return t
}

// scatterExhibit is the gallery's entry: customers by net revenue and
// margin, one of them at a loss.
func scatterExhibit() Exhibit {
	points := []ScatterPoint{{Label: "Gulf Retail", X: 1_284_330, Y: 412_000, ExactX: Money("1284330.00", "AED")}, {Label: "Marina Foods", X: 642_000, Y: 118_400},
		{Label: "Oasis Hotels", X: 418_250, Y: -36_900}, {Label: "Palm Clinics", X: 305_900, Y: 96_200}, {Label: "Harbour Supply", X: 188_400, Y: 51_300},
		{Label: "Desert Labs", X: 96_120, Y: 8_700}}
	return Exhibit{"Scatter", Scatter{Title: Raw("Net revenue and margin by customer"), Sub: Raw("2026, AED"), Category: Raw("Customer"),
		X: Raw("Net revenue"), Y: Raw("Margin"), Points: points, Span: 12}}
}
