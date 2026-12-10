package ds

import (
	"context"
	"fmt"
	"io"
	"math/bits"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Kinds of chart this package draws; the design system's others follow
// with the screens that need them. Part of a whole is never a pie or a
// donut, and no chart has two value axes (ADR-0085).
const (
	BarChart  = "bar"
	LineChart = "line"
)

// Point is one value of a chart's series: a whole number (an amount's
// whole units or a count, never a float), under its category.
type Point struct {
	Label string // the category: a month, a customer
	Value int64  // at or above zero; a negative value is drawn as zero and said in the table
	Exact string // the exact value as the tooltip and the table say it; "": the whole number, grouped
}

// Chart is a chart of one series, drawn by the server as SVG after the
// design system's rules: one value axis from zero, the first chart colour,
// a tooltip and a tab stop on every mark, the peak or the last value
// labelled, and the same numbers as a table one click away. Use a Stat
// for a single number and a Table when the exact values matter most.
type Chart struct {
	Kind     string // BarChart (the default) or LineChart
	Title    Msg
	Sub      Msg // the period and the unit: "2026, AED"
	Category Msg // what the points are: "Month"
	Series   Msg // what is measured: "Revenue"
	Points   []Point
	Span     int
}

// Render draws the chart; without points, nothing.
func (c Chart) Render(ctx context.Context, w io.Writer) error {
	if len(c.Points) == 0 {
		return nil
	}
	return draw(ctx, w, c.view())
}

// The plot's geometry, in the units of the SVG's view box.
const (
	chartW, chartH       = 640, 240
	plotTop, plotBottom  = 12, 24
	plotStart            = 52
	barEnd, lineEnd      = 16, 96 // a line keeps room for its label at the end
	plotH                = chartH - plotTop - plotBottom
	gridSteps            = 4
	maxAxisLabels        = 12
	barWidth, barRadius  = 24, 4
	baseline             = plotTop + plotH
	labelRise, labelDrop = 6, 4
)

// svg draws the plot.
func (c Chart) svg() templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		top := axisTop(c.Points)
		var b strings.Builder
		fmt.Fprintf(&b, `<svg viewBox="0 0 %d %d" role="group" aria-label="%s">`, chartW, chartH, templ.EscapeString(c.Title.String(ctx)))
		end := barEnd
		if c.Kind == LineChart {
			end = lineEnd
		}
		grid(&b, top, chartW-end)
		if c.Kind == LineChart {
			c.line(ctx, &b, top)
		} else {
			c.bars(ctx, &b, top)
		}
		b.WriteString(`</svg>`)
		return write(w, b.String())
	})
}

// axisTop is the value axis's top: the smallest of 4, 8, 20, 40, 80, …
// (four steps of 1, 2 or 5 times a power of ten) that holds every point.
func axisTop(points []Point) int64 {
	var most int64
	for _, p := range points {
		most = max(most, p.Value)
	}
	need := most / gridSteps // a step that holds the largest value in four
	if most%gridSteps != 0 {
		need++
	}
	for mag := int64(1); mag <= 1e17; mag *= 10 {
		for _, m := range []int64{1, 2, 5} {
			if step := m * mag; step >= need {
				return step * gridSteps
			}
		}
	}
	return most
}

// rise is how far above the baseline v is drawn on an axis to top, in
// whole units: v×plotH/top without overflow, a negative value as zero
// and one above the axis at its top.
func rise(v, top int64) int {
	if v <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(min(v, top)), plotH)
	q, _ := bits.Div64(hi, lo, uint64(top)) // v ≤ top, so the quotient is at most plotH
	return int(q)                           //nolint:gosec // G115: at most plotH
}

// grid draws the value axis: a line and a compact label at each step.
func grid(b *strings.Builder, top int64, end int) {
	for i := range gridSteps + 1 {
		v := top / gridSteps * int64(i)
		y := baseline - rise(v, top)
		cls := "erp-grid"
		if i == 0 {
			cls = "erp-baseline"
		}
		fmt.Fprintf(b, `<line class="%s" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d" text-anchor="end">%s</text>`,
			cls, plotStart, end, y, y, plotStart-8, y+labelDrop, Compact(v))
	}
}

// exact is the point's value as the tooltip and the table say it.
func (p Point) exact(ctx context.Context) string {
	if p.Exact != "" {
		return p.Exact
	}
	return Number(strconv.FormatInt(p.Value, 10)).Figure(ctx)
}

// mark opens a point's group: a tab stop with the point's name and value,
// and its tooltip.
func (c Chart) mark(ctx context.Context, b *strings.Builder, p Point) {
	exact, series := templ.EscapeString(p.exact(ctx)), templ.EscapeString(c.Series.String(ctx))
	label := templ.EscapeString(p.Label)
	fmt.Fprintf(b, `<g tabindex="0" role="img" aria-label="%s: %s %s" data-tip="%s&#10;%s %s">`, label, series, exact, label, series, exact)
}

// every is which axis labels are written so that they do not run into
// each other: every one up to maxAxisLabels points, then every second, …
func every(n int) int { return (n + maxAxisLabels - 1) / maxAxisLabels }

// bars draws a column per point, with the peak labelled.
func (c Chart) bars(ctx context.Context, b *strings.Builder, top int64) {
	n := len(c.Points)
	band := (chartW - plotStart - barEnd) / n
	width := min(barWidth, max(2, band*6/10))
	peak := 0
	for i, p := range c.Points {
		if p.Value > c.Points[peak].Value {
			peak = i
		}
		x, h := plotStart+band*i+(band-width)/2, rise(p.Value, top)
		r := min(barRadius, h, width/2)
		c.mark(ctx, b, p)
		fmt.Fprintf(b, `<rect class="erp-hit" x="%d" y="%d" width="%d" height="%d"/>`, plotStart+band*i, plotTop, band, plotH)
		fmt.Fprintf(b, `<path class="c1" d="M%d,%dV%dQ%d,%d %d,%dH%dQ%d,%d %d,%dV%dZ"/></g>`,
			x, baseline, baseline-h+r, x, baseline-h, x+r, baseline-h, x+width-r, x+width, baseline-h, x+width, baseline-h+r, baseline)
		if i%every(n) == 0 {
			fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle">%s</text>`, plotStart+band*i+band/2, chartH-labelRise, templ.EscapeString(p.Label))
		}
	}
	p := c.Points[peak]
	fmt.Fprintf(b, `<text class="erp-chart-value" x="%d" y="%d" text-anchor="middle">%s</text>`,
		plotStart+band*peak+band/2, baseline-rise(p.Value, top)-labelRise, Compact(p.Value))
}

// line draws the series as a line, its last value marked and labelled.
func (c Chart) line(ctx context.Context, b *strings.Builder, top int64) {
	n := len(c.Points)
	width := chartW - plotStart - lineEnd
	xs, ys := make([]int, n), make([]int, n)
	var points []string
	for i, p := range c.Points {
		xs[i], ys[i] = plotStart+width/2, baseline-rise(p.Value, top)
		if n > 1 {
			xs[i] = plotStart + width*i/(n-1)
		}
		points = append(points, strconv.Itoa(xs[i])+","+strconv.Itoa(ys[i]))
	}
	fmt.Fprintf(b, `<polyline class="erp-line s1" points="%s"/>`, strings.Join(points, " "))
	band := width / n
	for i, p := range c.Points {
		c.mark(ctx, b, p)
		fmt.Fprintf(b, `<rect class="erp-hit" x="%d" y="%d" width="%d" height="%d"/>`, max(0, xs[i]-band/2), plotTop, band, plotH)
		fmt.Fprintf(b, `<line class="erp-rule" x1="%d" x2="%d" y1="%d" y2="%d"/><circle class="erp-dot c1" cx="%d" cy="%d" r="4"/></g>`,
			xs[i], xs[i], plotTop, baseline, xs[i], ys[i])
		if i%every(n) == 0 {
			fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle">%s</text>`, xs[i], chartH-labelRise, templ.EscapeString(p.Label))
		}
	}
	last := c.Points[n-1]
	fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d">%s <tspan class="erp-chart-value">%s</tspan></text>`,
		xs[n-1]+10, ys[n-1]+labelDrop, templ.EscapeString(c.Series.String(ctx)), Compact(last.Value))
}

// table is the chart's numbers as a table.
func (c Chart) table(ctx context.Context) Table {
	t := Table{Caption: c.Title, Density: "compact", Columns: []Column{{Label: c.Category}, {Label: c.Series, Numeric: true}}}
	for _, p := range c.Points {
		t.Rows = append(t.Rows, Row{Cells: []templ.Component{Raw(p.Label), Raw(p.exact(ctx))}})
	}
	return t
}

func (c Chart) sub() templ.Component { return when(!c.Sub.Empty(), chartSub(c.Sub)) }

func (c Chart) attrs() templ.Attributes { return class("erp-card", "erp-chart", span(c.Span)) }

// tableLabel is the summary that opens the chart's table.
func tableLabel() templ.Component { return T(i18n.DSViewAsTable) }
