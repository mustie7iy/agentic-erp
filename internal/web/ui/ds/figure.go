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

// The design system's second set of charts (v2.1/v2.2, ADR-0085 As
// built): Sankey, Treemap, Donut, Funnel, Bullet, Scatter, Gantt and
// BoxPlot. Like Chart they are drawn by the server as SVG with whole
// numbers only (never a float), every mark a tab stop with its name and
// exact value as its label and tooltip, a word beside every colour, and
// the same numbers as a table one click away.

// Datum is one named value of a part-of-whole, flow or step chart: whole
// units (an amount's or a count), never a float.
type Datum struct {
	Label string
	Value int64  // a value at or below zero is not drawn; the table says it
	Exact Amount // the exact value as the tooltip and the table say it; without a value, the whole number
}

// point is the datum as a signed chart's point, whose exact value and
// table cell it shares.
func (d Datum) point() SignedPoint {
	return SignedPoint{Label: d.Label, Value: d.Value, Exact: d.Exact}
}

// Chart colours a screen may give a mark in place of its place's: the
// positive, negative and total colours of the waterfall.
const (
	ChartPositive = "pos"
	ChartNegative = "neg"
	ChartTotal    = "total"
)

// fill is the fill class of the i-th mark of a chart with the tone: the
// tone's colour, or the i-th of the eight categorical ones.
func fill(tone string, i int) string {
	if tone != "" {
		return "c-" + tone
	}
	return "c" + strconv.Itoa(i%8+1)
}

// ink is the class of a label written on a mark of the fill, which reads
// on it in both themes (erpds.css).
func ink(fill string) string { return "ink-" + strings.TrimPrefix(fill, "c-") }

// share is v's part of size when total is all of it, in whole units,
// without overflow: zero for a value at or below zero, all of size for
// one at or above the total.
func share(v, total int64, size int) int {
	if v <= 0 || total <= 0 || size <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(min(v, total)), uint64(size)) //nolint:gosec // G115: both are above zero
	q, _ := bits.Div64(hi, lo, uint64(total))                 // v ≤ total, so the quotient is at most size
	return int(q)                                             //nolint:gosec // G115: at most size
}

// total is the sum of the values above zero, at most signedLimit.
func total(values ...int64) int64 {
	var sum int64
	for _, v := range values {
		if v > 0 {
			sum = min(signedLimit, sum+min(v, signedLimit))
		}
	}
	return sum
}

// percent is v's share of the total in percent with one decimal,
// truncated, in the locale's digits and with its sign: "12.5%".
func percent(ctx context.Context, v, all int64) string {
	p := permille(v, all)
	return M(i18n.DSPercent, Number(strconv.FormatInt(p/10, 10)+"."+strconv.FormatInt(p%10, 10)).Figure(ctx)).String(ctx)
}

// permille is v in thousandths of all, truncated: above 1000 when v is
// more than all (a step of a process above its first), at most a million
// times all; zero when either is not above zero.
func permille(v, all int64) int64 {
	if v <= 0 || all <= 0 {
		return 0
	}
	if v/all >= 1_000_000 {
		return 1_000_000_000
	}
	hi, lo := bits.Mul64(uint64(v), 1000)   //nolint:gosec // G115: v is above zero
	q, _ := bits.Div64(hi, lo, uint64(all)) //nolint:gosec // G115: all is above zero; the quotient is below a billion, so it fits
	return int64(q)                         //nolint:gosec // G115: below a billion
}

// openSVG starts a drawing of the size, named by the chart's title.
func openSVG(ctx context.Context, b *strings.Builder, w, h int, title Msg) {
	fmt.Fprintf(b, `<svg viewBox="0 0 %d %d" role="group" aria-label="%s">`, w, h, templ.EscapeString(title.String(ctx)))
}

// openMark starts a mark's group: a tab stop whose label and tooltip are
// its name and what it says; its name alone when it says nothing.
func openMark(b *strings.Builder, name, says string) {
	name = templ.EscapeString(name)
	if says == "" {
		fmt.Fprintf(b, `<g tabindex="0" role="img" aria-label="%s" data-tip="%s">`, name, name)
		return
	}
	says = templ.EscapeString(says)
	fmt.Fprintf(b, `<g tabindex="0" role="img" aria-label="%s: %s" data-tip="%s&#10;%s">`, name, says, name, says)
}

// clip is the label cut to n characters, its end marked, so that it fits
// the room it is written in.
func clip(label string, n int) string {
	r := []rune(label)
	if len(r) <= n {
		return label
	}
	if n < 2 {
		return ""
	}
	return string(r[:n-1]) + "…"
}

// plot is a drawing written by fn into one string.
func plot(fn func(ctx context.Context, b *strings.Builder)) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		var b strings.Builder
		fn(ctx, &b)
		return write(w, b.String())
	})
}

// valueTable is a chart's data as a table of two columns, and a third
// with each value's share of the whole when shares is set: of whole when
// it is above zero (a figure the screen was given), else of the values
// above zero added up.
func valueTable(ctx context.Context, caption, category, series Msg, data []Datum, shares Msg, whole int64) Table {
	t := Table{Caption: caption, Density: "compact", Columns: []Column{{Label: category}, {Label: series, Numeric: true}}}
	if !shares.Empty() {
		t.Columns = append(t.Columns, Column{Label: shares, Numeric: true})
	}
	values := make([]int64, len(data))
	for i, d := range data {
		values[i] = d.Value
	}
	all := total(values...)
	if whole > 0 {
		all = whole
	}
	for _, d := range data {
		cells := []templ.Component{Raw(d.Label), d.point().cell()}
		if !shares.Empty() {
			cells = append(cells, Raw(percent(ctx, d.Value, all)))
		}
		t.Rows = append(t.Rows, Row{Cells: cells})
	}
	return t
}

// Sum is the values above zero added up without overflow, at most the
// largest value a chart draws: the size of a mark that stands for several
// parts, which is the drawing's and never shown as a figure.
func Sum(values ...int64) int64 { return total(values...) }
