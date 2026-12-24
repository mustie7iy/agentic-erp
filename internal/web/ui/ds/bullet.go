package ds

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/a-h/templ"
)

// BulletRow is one measure of a bullet chart against its target.
type BulletRow struct {
	Label       string
	Value       int64  // whole units at or above zero; a negative one is drawn as zero and said in the table
	Exact       Amount // without a value, the whole number
	Target      int64
	TargetExact Amount
	NoTarget    bool // the row has no target: its bar stands alone
}

// Bullet compares each row's measure with its target (a supplier's
// observed lead time with the planned one): a bar per row for the
// measure on a track, the target a mark across it, on one value axis
// from zero for every row; the tooltip and the table say both.
type Bullet struct {
	Title, Sub Msg
	Category   Msg // what the rows are: "Supplier"
	Series     Msg // what is measured: "Observed"
	Target     Msg // what it is measured against: "Planned"
	Rows       []BulletRow
	Span       int
}

// The bullet chart's geometry: the rows' names, then their bars.
const (
	bulletW        = 640
	bulletName     = 168
	bulletEnd      = 600
	bulletRow      = 32
	bulletTrack    = 20
	bulletBar      = 8
	bulletAxis     = 20 // the axis's labels under the rows
	bulletNameChar = 22
)

// Render draws the chart; without a row, nothing.
func (c Bullet) Render(ctx context.Context, w io.Writer) error {
	if len(c.Rows) == 0 {
		return nil
	}
	return draw(ctx, w, figure(c.Span, c.Title, c.Sub, plot(c.svg), c.table()))
}

// says is what a row's tooltip says: its measure and its target.
func (c Bullet) says(ctx context.Context, r BulletRow) string {
	out := c.Series.String(ctx) + " " + SignedPoint{Value: r.Value, Exact: r.Exact}.exact(ctx)
	if !r.NoTarget {
		out += " · " + c.Target.String(ctx) + " " + SignedPoint{Value: r.Target, Exact: r.TargetExact}.exact(ctx)
	}
	return out
}

// svg draws the axis, then a track, a bar and a target mark per row.
func (c Bullet) svg(ctx context.Context, b *strings.Builder) {
	points := make([]Point, 0, 2*len(c.Rows))
	for _, r := range c.Rows {
		points = append(points, Point{Value: r.Value}, Point{Value: r.Target})
	}
	top, width := axisTop(points), bulletEnd-bulletName
	height := plotTop + bulletRow*len(c.Rows) + bulletAxis
	openSVG(ctx, b, bulletW, height, c.Title)
	for i := range gridSteps + 1 {
		x := bulletName + width*i/gridSteps
		fmt.Fprintf(b, `<line class="erp-grid" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d" text-anchor="middle">%s</text>`,
			x, x, plotTop, height-bulletAxis, x, height-labelRise, Compact(top/gridSteps*int64(i)))
	}
	for i, r := range c.Rows {
		y := plotTop + bulletRow*i
		openMark(b, r.Label, c.says(ctx, r))
		fmt.Fprintf(b, `<rect class="erp-track" x="%d" y="%d" width="%d" height="%d"/>`, bulletName, y, width, bulletTrack)
		fmt.Fprintf(b, `<rect class="c1" x="%d" y="%d" width="%d" height="%d"/>`, bulletName, y+(bulletTrack-bulletBar)/2, share(r.Value, top, width), bulletBar)
		if !r.NoTarget {
			x := bulletName + share(r.Target, top, width)
			fmt.Fprintf(b, `<line class="erp-target" x1="%d" x2="%d" y1="%d" y2="%d"/>`, x, x, y+2, y+bulletTrack-2)
		}
		fmt.Fprintf(b, `</g><text class="erp-chart-name" x="%d" y="%d" text-anchor="end">%s</text>`, bulletName-12, y+bulletTrack/2+labelDrop,
			templ.EscapeString(clip(r.Label, bulletNameChar)))
	}
	b.WriteString(`</svg>`)
}

// table is every row with its measure and its target.
func (c Bullet) table() Table {
	t := Table{Caption: c.Title, Density: "compact", Columns: []Column{{Label: c.Category}, {Label: c.Series, Numeric: true}, {Label: c.Target, Numeric: true}}}
	for _, r := range c.Rows {
		target := SignedPoint{Value: r.Target, Exact: r.TargetExact}.cell()
		if r.NoTarget {
			target = Dash
		}
		t.Rows = append(t.Rows, Row{Cells: []templ.Component{Raw(r.Label), SignedPoint{Value: r.Value, Exact: r.Exact}.cell(), target}})
	}
	return t
}

// bulletExhibit is the gallery's entry: suppliers' observed lead times
// against the planned ones, in days.
func bulletExhibit() Exhibit {
	var rows []BulletRow
	for i, v := range [][2]int64{{12, 10}, {7, 14}, {21, 14}, {9, 9}} {
		rows = append(rows, BulletRow{Label: "Supplier 10000" + strconv.Itoa(i+1), Value: v[0], Target: v[1]})
	}
	rows = append(rows, BulletRow{Label: "Supplier 100005", Value: 16, NoTarget: true})
	return Exhibit{"Bullet", Bullet{Title: Raw("Lead time against plan"), Sub: Raw("Days, 2026"), Category: Raw("Supplier"), Series: Raw("Observed"),
		Target: Raw("Planned"), Rows: rows, Span: 12}}
}
