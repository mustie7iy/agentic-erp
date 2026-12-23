package ds

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
)

// GanttBar is a thing that runs from one day to another.
type GanttBar struct {
	Label      string
	Start, End time.Time // days; an end before the start is drawn as one day
	Tone       string    // "": the first chart colour; ChartPositive, ChartNegative or ChartTotal
	State      Msg       // what the tooltip and the table say of it: its status
}

// Gantt shows when things run (leases from commencement to end): a bar
// per row on one time axis, the years or months marked, today a line
// across; the tooltip and the table say each row's days.
type Gantt struct {
	Title, Sub Msg
	Category   Msg // what the rows are: "Lease"
	Start, End Msg // the table's columns: "Commencement", "End"
	State      Msg // the table's column of each row's State; "": none
	Today      time.Time
	Rows       []GanttBar
	Span       int
}

// The Gantt's geometry.
const (
	ganttW        = 640
	ganttName     = 168
	ganttEnd      = 624
	ganttRow      = 24
	ganttBar      = 14
	ganttAxis     = 20
	ganttNameChar = 22
	ganttTicks    = 8 // at most this many marks on the time axis
	day           = 24 * time.Hour
)

// Render draws the chart; without a row, nothing.
func (g Gantt) Render(ctx context.Context, w io.Writer) error {
	if len(g.Rows) == 0 {
		return nil
	}
	return draw(ctx, w, figure(g.Span, g.Title, g.Sub, plot(g.svg), g.table()))
}

// window is the first and the day after the last day drawn: every row's
// days, and today's.
func (g Gantt) window() (from, to time.Time) {
	from, to = g.Today, g.Today
	for _, r := range g.Rows {
		start, end := r.days()
		if from.IsZero() || start.Before(from) {
			from = start
		}
		if end.After(to) {
			to = end
		}
	}
	return from, to.Add(day)
}

// days are the bar's first day and its last, the end held at the start
// when it is before it.
func (r GanttBar) days() (start, end time.Time) {
	if r.End.Before(r.Start) {
		return r.Start, r.Start
	}
	return r.Start, r.End
}

// at is where a day stands on the axis from from to to, in whole units
// of width.
func at(t, from, to time.Time, width int) int {
	return share(int64(t.Sub(from)/day), int64(to.Sub(from)/day), width)
}

// ticks are the first days of the years the window covers, or of its
// months when it covers less than three years, thinned to at most
// ganttTicks.
func ticks(from, to time.Time) []time.Time {
	var out []time.Time
	t := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, from.Location())
	months := 1
	if to.Sub(from) > 3*365*day {
		t, months = time.Date(from.Year(), 1, 1, 0, 0, 0, 0, from.Location()), 12
	}
	for ; t.Before(to); t = t.AddDate(0, months, 0) {
		if !t.Before(from) {
			out = append(out, t)
		}
	}
	keep := (len(out) + ganttTicks - 1) / ganttTicks
	var thinned []time.Time
	for i, t := range out {
		if i%max(1, keep) == 0 {
			thinned = append(thinned, t)
		}
	}
	return thinned
}

// tickLabel is a mark's label: its year, or its year and month.
func tickLabel(t time.Time, years bool) string {
	if years {
		return strconv.Itoa(t.Year())
	}
	return t.Format("2006-01")
}

// svg draws the time axis, a bar per row and today's line.
func (g Gantt) svg(ctx context.Context, b *strings.Builder) {
	from, to := g.window()
	width, height := ganttEnd-ganttName, plotTop+ganttRow*len(g.Rows)+ganttAxis
	openSVG(ctx, b, ganttW, height, g.Title)
	years := to.Sub(from) > 3*365*day
	for _, t := range ticks(from, to) {
		x := ganttName + at(t, from, to, width)
		fmt.Fprintf(b, `<line class="erp-grid" x1="%d" x2="%d" y1="%d" y2="%d"/><text x="%d" y="%d">%s</text>`,
			x, x, plotTop, height-ganttAxis, x+2, height-labelRise, tickLabel(t, years))
	}
	for i, r := range g.Rows {
		start, end := r.days()
		x0, x1, y := ganttName+at(start, from, to, width), ganttName+at(end.Add(day), from, to, width), plotTop+ganttRow*i
		openMark(b, r.Label, g.says(ctx, r))
		fmt.Fprintf(b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="2"/></g>`, fill(r.Tone, 0), x0, y+(ganttRow-ganttBar)/2, max(2, x1-x0), ganttBar)
		fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d" text-anchor="end">%s</text>`, ganttName-12, y+ganttRow/2+labelDrop,
			templ.EscapeString(clip(r.Label, ganttNameChar)))
	}
	if !g.Today.IsZero() {
		x := ganttName + at(g.Today, from, to, width)
		fmt.Fprintf(b, `<line class="erp-today" x1="%d" x2="%d" y1="%d" y2="%d"/>`, x, x, plotTop/2, height-ganttAxis)
	}
	b.WriteString(`</svg>`)
}

// says is what a row's tooltip says: its days and its state.
func (g Gantt) says(ctx context.Context, r GanttBar) string {
	out := r.Start.Format(time.DateOnly) + " – " + r.End.Format(time.DateOnly)
	if !r.State.Empty() {
		out += " · " + r.State.String(ctx)
	}
	return out
}

// table is every row with its days and, when the rows have one, its state.
func (g Gantt) table() Table {
	t := Table{Caption: g.Title, Density: "compact", Columns: []Column{{Label: g.Category}, {Label: g.Start}, {Label: g.End}}}
	if !g.State.Empty() {
		t.Columns = append(t.Columns, Column{Label: g.State})
	}
	for _, r := range g.Rows {
		cells := []templ.Component{Raw(r.Label), Date(r.Start), Date(r.End)}
		if !g.State.Empty() {
			cells = append(cells, r.State)
		}
		t.Rows = append(t.Rows, Row{Cells: cells})
	}
	return t
}

// ganttExhibit is the gallery's entry: leases from commencement to end,
// one of them ended.
func ganttExhibit() Exhibit {
	d := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }
	rows := []GanttBar{{Label: "LS-0001 Office, Dubai", Start: d(2024, time.January), End: d(2028, time.December).AddDate(0, 0, 30), State: Raw("Active")},
		{Label: "LS-0002 Warehouse, Jebel Ali", Start: d(2025, time.July), End: d(2030, time.June).AddDate(0, 0, 29), State: Raw("Active")},
		{Label: "LS-0003 Vehicles", Start: d(2023, time.March), End: d(2026, time.February).AddDate(0, 0, 27), Tone: ChartTotal, State: Raw("Ended")},
		{Label: "LS-0004 Showroom, Abu Dhabi", Start: d(2027, time.January), End: d(2031, time.December).AddDate(0, 0, 30), State: Raw("Draft")}}
	return Exhibit{"Gantt", Gantt{Title: Raw("Lease terms"), Sub: Raw("Commencement to end"), Category: Raw("Lease"), Start: Raw("Commencement"),
		End: Raw("End"), State: Raw("Status"), Today: time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC), Rows: rows, Span: 12}}
}
