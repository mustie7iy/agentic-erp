package ds

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Box is how one group's values spread, as the API computed it: the
// lowest, the quartiles and the highest, in whole units.
type Box struct {
	Label                    string
	Min, Q1, Median, Q3, Max int64
}

// BoxPlot compares how the values of a few groups spread (the days
// suppliers take to deliver): a box per group from its lower to its upper
// quartile with its median across it, and whiskers to its lowest and
// highest value, on one value axis; the tooltip and the table say all
// five. The workspace computes no statistic: the five come from the API.
type BoxPlot struct {
	Title, Sub Msg
	Category   Msg // what the groups are: "Supplier"
	Series     Msg // what is measured, the axis's unit: "Days"
	Boxes      []Box
	Span       int
}

// boxWidth is a box's width at most.
const boxWidth = 40

// boxKeys name a box's five values, in their order.
var boxKeys = []i18n.Key{i18n.DSMinimum, i18n.DSLowerQuartile, i18n.DSMedian, i18n.DSUpperQuartile, i18n.DSMaximum}

// Render draws the chart; without a box, nothing.
func (c BoxPlot) Render(ctx context.Context, w io.Writer) error {
	if len(c.Boxes) == 0 {
		return nil
	}
	return draw(ctx, w, figure(c.Span, c.Title, c.Sub, plot(c.svg), c.table()))
}

// five are a box's five values in their order.
func (x Box) five() []int64 { return []int64{x.Min, x.Q1, x.Median, x.Q3, x.Max} }

// says is what a box's tooltip says: its five values.
func (x Box) says(ctx context.Context) string {
	parts := make([]string, 0, len(boxKeys))
	for i, v := range x.five() {
		parts = append(parts, M(boxKeys[i]).String(ctx)+" "+Number(strconv.FormatInt(v, 10)).Figure(ctx))
	}
	return strings.Join(parts, " · ")
}

// svg draws the value axis, then a box and its whiskers per group.
func (c BoxPlot) svg(ctx context.Context, b *strings.Builder) {
	var points []SignedPoint
	for _, x := range c.Boxes {
		for _, v := range x.five() {
			points = append(points, SignedPoint{Value: v})
		}
	}
	a := axisOf(points)
	openSVG(ctx, b, chartW, chartH, c.Title)
	a.grid(b)
	n := len(c.Boxes)
	band := (chartW - plotStart - barEnd) / n
	width := min(boxWidth, max(4, band*6/10))
	y := func(v int64) int { return plotTop + plotH - a.offset(v, plotH) }
	for i, x := range c.Boxes {
		mid := plotStart + band*i + band/2
		openMark(b, x.Label, x.says(ctx))
		fmt.Fprintf(b, `<rect class="erp-hit" x="%d" y="%d" width="%d" height="%d"/>`, plotStart+band*i, plotTop, band, plotH)
		fmt.Fprintf(b, `<line class="erp-whisker" x1="%d" x2="%d" y1="%d" y2="%d"/>`, mid, mid, y(x.Max), y(x.Min))
		fmt.Fprintf(b, `<line class="erp-whisker" x1="%d" x2="%d" y1="%d" y2="%d"/><line class="erp-whisker" x1="%d" x2="%d" y1="%d" y2="%d"/>`,
			mid-width/4, mid+width/4, y(x.Max), y(x.Max), mid-width/4, mid+width/4, y(x.Min), y(x.Min))
		top, bottom := min(y(x.Q3), y(x.Q1)), max(y(x.Q3), y(x.Q1))
		fmt.Fprintf(b, `<rect class="c1" x="%d" y="%d" width="%d" height="%d" rx="2"/>`, mid-width/2, top, width, max(1, bottom-top))
		fmt.Fprintf(b, `<line class="erp-median" x1="%d" x2="%d" y1="%d" y2="%d"/></g>`, mid-width/2, mid+width/2, y(x.Median), y(x.Median))
		if i%every(n) == 0 {
			fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle">%s</text>`, mid, chartH-labelRise, templ.EscapeString(clip(x.Label, band/7)))
		}
	}
	b.WriteString(`</svg>`)
}

// table is every group with its five values.
func (c BoxPlot) table() Table {
	t := Table{Caption: c.Title, Density: "compact", Columns: []Column{{Label: c.Category}}}
	for _, k := range boxKeys {
		t.Columns = append(t.Columns, Column{Label: M(k), Numeric: true})
	}
	for _, x := range c.Boxes {
		cells := []templ.Component{Raw(x.Label)}
		for _, v := range x.five() {
			cells = append(cells, Number(strconv.FormatInt(v, 10)))
		}
		t.Rows = append(t.Rows, Row{Cells: cells})
	}
	return t
}

// boxPlotExhibit is the gallery's entry: the days suppliers took to
// deliver, by supplier.
func boxPlotExhibit() Exhibit {
	return Exhibit{"BoxPlot", BoxPlot{Title: Raw("Delivery days by supplier"), Sub: Raw("2026, days"), Category: Raw("Supplier"), Series: Raw("Days"),
		Boxes: []Box{{Label: "100001", Min: 4, Q1: 7, Median: 9, Q3: 12, Max: 21}, {Label: "100002", Min: 2, Q1: 3, Median: 4, Q3: 6, Max: 9},
			{Label: "100003", Min: 10, Q1: 14, Median: 18, Q3: 25, Max: 40}}, Span: 6}}
}
