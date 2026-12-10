package ds

import (
	"context"
	"fmt"
	"io"
	"math/bits"
	"strconv"
	"strings"

	"github.com/a-h/templ"
)

// SignedPoint is one value of a signed chart's series: a whole number
// that may be below zero (a balance's whole units, never a float), under
// its category.
type SignedPoint struct {
	Label string // the category as the tooltip and the table say it: a period
	Axis  string // the category under the axis, where Label is too long for it; "": Label
	Value int64  // drawn between −signedLimit and signedLimit
	Exact Amount // the exact value as the tooltip and the table say it; without a value, the whole number
}

// SignedChart is a chart of one series whose values may be negative (a
// balance by period, ADR-0085 §6): a bar per point from the zero line, up
// in the first chart colour and down in the negative one, on one value
// axis that holds both; a tooltip and a tab stop on every mark, the last
// value labelled, and the same numbers as a table one click away. Chart
// draws a negative value as zero, so a series that can go below zero is
// drawn with this.
type SignedChart struct {
	Title    Msg
	Sub      Msg // the period and the unit: "from 2026-12-10, AED"
	Category Msg // what the points are: "Period"
	Series   Msg // what is measured: "Balance"
	Points   []SignedPoint
	Span     int
}

// Render draws the chart; without points, nothing.
func (c SignedChart) Render(ctx context.Context, w io.Writer) error {
	if len(c.Points) == 0 {
		return nil
	}
	return draw(ctx, w, c.view())
}

// signedLimit is the largest magnitude drawn to scale: a value beyond it
// ends at the plot's edge, so the axis's arithmetic stays within 64 bits.
const signedLimit = 1_000_000_000_000_000_000

// signedAxis is a signed chart's value axis: up steps above the zero
// line and down below it, each of step.
type signedAxis struct {
	step     int64
	up, down int
}

// magnitude is how far v is from zero, at most signedLimit.
func magnitude(v int64) int64 {
	if v < 0 {
		v = -max(v, -signedLimit)
	}
	return min(v, signedLimit)
}

// axisOf is the axis that holds every point: the step of the bar chart's
// axis (axisTop) for the largest magnitude, as many steps above zero as
// the highest value needs and below as the lowest does, one above when
// every value is zero.
func axisOf(points []SignedPoint) signedAxis {
	var hi, lo int64
	for _, p := range points {
		if p.Value >= 0 {
			hi = max(hi, magnitude(p.Value))
		} else {
			lo = max(lo, magnitude(p.Value))
		}
	}
	a := signedAxis{step: axisTop([]Point{{Value: max(hi, lo)}}) / gridSteps}
	a.up, a.down = int((hi+a.step-1)/a.step), int((lo+a.step-1)/a.step)
	if a.up+a.down == 0 {
		a.up = 1
	}
	return a
}

// zero is the zero line's place in the plot.
func (a signedAxis) zero() int { return plotTop + plotH*a.up/(a.up+a.down) }

// length is how long the bar of v is, in whole units: its magnitude over
// the axis's whole span times the plot's height, without overflow.
func (a signedAxis) length(v int64) int {
	span := uint64(a.up+a.down) * uint64(a.step)      //nolint:gosec // G115: at most eight steps of at most signedLimit/2
	hi, lo := bits.Mul64(uint64(magnitude(v)), plotH) //nolint:gosec // G115: a magnitude is not negative
	q, _ := bits.Div64(hi, lo, span)                  // the magnitude is at most the span, so the quotient is at most plotH
	return int(min(q, plotH))                         //nolint:gosec // G115: at most plotH
}

// exact is the point's value as the tooltip says it: the amount in the
// person's locale with its currency, or the whole number.
func (p SignedPoint) exact(ctx context.Context) string {
	if p.Exact.Value == "" {
		return Number(strconv.FormatInt(p.Value, 10)).Figure(ctx)
	}
	return strings.TrimSpace(p.Exact.Figure(ctx) + " " + p.Exact.Currency)
}

// cell is the point's value as the table shows it.
func (p SignedPoint) cell() templ.Component {
	if p.Exact.Value == "" {
		return Number(strconv.FormatInt(p.Value, 10))
	}
	return p.Exact
}

// axisLabel is the point's category under the axis.
func (p SignedPoint) axisLabel() string {
	if p.Axis != "" {
		return p.Axis
	}
	return p.Label
}

// svg draws the plot.
func (c SignedChart) svg() templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		a := axisOf(c.Points)
		var b strings.Builder
		fmt.Fprintf(&b, `<svg viewBox="0 0 %d %d" role="group" aria-label="%s">`, chartW, chartH, templ.EscapeString(c.Title.String(ctx)))
		a.grid(&b)
		c.bars(ctx, &b, a)
		b.WriteString(`</svg>`)
		return write(w, b.String())
	})
}

// grid draws the value axis: a line and a compact label at each step, the
// zero line as the baseline.
func (a signedAxis) grid(b *strings.Builder) {
	for i := -a.down; i <= a.up; i++ {
		y := plotTop + plotH*(a.up-i)/(a.up+a.down)
		cls := "erp-grid"
		if i == 0 {
			cls = "erp-baseline"
		}
		fmt.Fprintf(b, `<line class="%s" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d" text-anchor="end">%s</text>`,
			cls, plotStart, chartW-barEnd, y, y, plotStart-8, y+labelDrop, Compact(a.step*int64(i)))
	}
}

// bars draws a bar per point from the zero line, and labels the last.
func (c SignedChart) bars(ctx context.Context, b *strings.Builder, a signedAxis) {
	n := len(c.Points)
	band := (chartW - plotStart - barEnd) / n
	width := min(barWidth, max(2, band*6/10))
	zero, series := a.zero(), templ.EscapeString(c.Series.String(ctx))
	top := zero
	for i, p := range c.Points {
		h, cls := a.length(p.Value), "c1"
		top = zero - h
		if p.Value < 0 {
			top, cls = zero, "c-neg"
		}
		label, exact := templ.EscapeString(p.Label), templ.EscapeString(p.exact(ctx))
		fmt.Fprintf(b, `<g tabindex="0" role="img" aria-label="%s: %s %s" data-tip="%s&#10;%s %s">`, label, series, exact, label, series, exact)
		fmt.Fprintf(b, `<rect class="erp-hit" x="%d" y="%d" width="%d" height="%d"/>`, plotStart+band*i, plotTop, band, plotH)
		fmt.Fprintf(b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d"/></g>`, cls, plotStart+band*i+(band-width)/2, top, width, h)
		if i%every(n) == 0 {
			fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle">%s</text>`, plotStart+band*i+band/2, chartH-labelRise, templ.EscapeString(p.axisLabel()))
		}
	}
	// The last value, over its bar, or over the zero line its bar hangs from.
	fmt.Fprintf(b, `<text class="erp-chart-value" x="%d" y="%d" text-anchor="middle">%s</text>`,
		plotStart+band*(n-1)+band/2, max(plotTop, top-labelRise), Compact(c.Points[n-1].Value))
}

// table is the chart's numbers as a table.
func (c SignedChart) table() Table {
	t := Table{Caption: c.Title, Density: "compact", Columns: []Column{{Label: c.Category}, {Label: c.Series, Numeric: true}}}
	for _, p := range c.Points {
		t.Rows = append(t.Rows, Row{Cells: []templ.Component{Raw(p.Label), p.cell()}})
	}
	return t
}

func (c SignedChart) sub() templ.Component { return when(!c.Sub.Empty(), chartSub(c.Sub)) }

func (c SignedChart) attrs() templ.Attributes { return class("erp-card", "erp-chart", span(c.Span)) }

// signedChartExhibit is the gallery's entry: a balance by week that goes
// below zero and comes back.
func signedChartExhibit() Exhibit {
	weeks := []int64{412_000, 268_500, 96_000, -58_250, -131_000, -24_000, 187_400, 305_000}
	var points []SignedPoint
	for i, v := range weeks {
		points = append(points, SignedPoint{Label: "2026-W" + strconv.Itoa(i+45), Axis: "W" + strconv.Itoa(i+45), Value: v,
			Exact: Money(strconv.FormatInt(v, 10)+".00", "AED")})
	}
	return Exhibit{"SignedChart", SignedChart{Title: Raw("Balance at week end"), Sub: Raw("from 2026-11-02, AED"), Category: Raw("Week"),
		Series: Raw("Balance"), Points: points, Span: 6}}
}
