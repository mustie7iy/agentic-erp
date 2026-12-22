package ds

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
)

// inView checks that every coordinate of the drawing is a whole number
// inside a view box of the width and height: no float reaches a page.
func inView(t *testing.T, got string, w, h int) {
	t.Helper()
	marks := coordinate.FindAllStringSubmatch(got, -1)
	if len(marks) == 0 {
		t.Fatalf("got %q, want a drawing", got)
	}
	for _, m := range marks {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			t.Errorf("coordinate %s: got %q, want a whole number", m[0], m[1])
			continue
		}
		limit := w
		if strings.HasPrefix(m[0], " y") || strings.HasPrefix(m[0], " height") {
			limit = h
		}
		if n < 0 || n > limit {
			t.Errorf("coordinate %s: got %d, want within 0 and %d", m[0], n, limit)
		}
	}
}

// contains checks that the markup holds each of want.
func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("got %q, want %q in it", got, w)
		}
	}
}

// lacks checks that the markup holds none of these.
func lacks(t *testing.T, got string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(got, w) {
			t.Errorf("got %q, want no %q in it", got, w)
		}
	}
}

// TestComplexChartsEmpty: a chart with nothing to draw draws nothing,
// not an empty card.
func TestComplexChartsEmpty(t *testing.T) {
	ctx := locale(t)
	for name, c := range map[string]templ.Component{
		"sankey without links":   Sankey{Title: Raw("Cash"), Nodes: []SankeyNode{{Label: "A"}, {Label: "B", Column: 1}}},
		"sankey with bad links":  Sankey{Title: Raw("Cash"), Nodes: []SankeyNode{{Label: "A"}, {Label: "B", Column: 1}}, Links: []SankeyLink{{From: 1, To: 0, Value: 5}, {From: 0, To: 7, Value: 5}, {From: -1, To: 1, Value: 5}, {From: 0, To: 1}}},
		"treemap none positive":  Treemap{Title: Raw("Spend"), Items: []Datum{{Label: "A"}, {Label: "B", Value: -4}}},
		"donut none positive":    Donut{Title: Raw("Spend"), Items: []Datum{{Label: "A"}}},
		"funnel without steps":   Funnel{Title: Raw("Cases")},
		"bullet without rows":    Bullet{Title: Raw("Lead time")},
		"scatter without points": Scatter{Title: Raw("Margin")},
		"gantt without rows":     Gantt{Title: Raw("Leases")},
		"box plot without boxes": BoxPlot{Title: Raw("Days")},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, ctx, c); got != "" {
				t.Errorf("got %q, want nothing", got)
			}
		})
	}
}

// TestComplexChartsInView: every chart of the gallery and every edge
// case draws whole numbers inside its view box.
func TestComplexChartsInView(t *testing.T) {
	ctx := locale(t)
	huge := []Datum{{Label: "A", Value: math.MaxInt64}, {Label: "B", Value: math.MaxInt64}, {Label: "C", Value: 1}}
	cases := map[string]struct {
		c    templ.Component
		w, h int
	}{
		"treemap huge":  {Treemap{Title: Raw("T"), Items: huge}, treemapW, treemapH},
		"treemap tall":  {Treemap{Title: Raw("T"), Items: []Datum{{Label: "A", Value: 1}, {Label: "B", Value: 1}, {Label: "C", Value: 1}, {Label: "D", Value: 1}, {Label: "E", Value: 1}}}, treemapW, treemapH},
		"donut huge":    {Donut{Title: Raw("D"), Items: huge}, donutW, donutH},
		"funnel huge":   {Funnel{Title: Raw("F"), Steps: huge}, funnelW, plotTop + funnelRow*3},
		"bullet huge":   {Bullet{Title: Raw("B"), Rows: []BulletRow{{Label: "A", Value: math.MaxInt64, Target: -5}}}, bulletW, plotTop + bulletRow + bulletAxis},
		"scatter huge":  {Scatter{Title: Raw("S"), Points: []ScatterPoint{{Label: "A", X: math.MaxInt64, Y: math.MinInt64}, {Label: "B"}}}, scatterW, scatterH},
		"box plot wide": {BoxPlot{Title: Raw("B"), Boxes: []Box{{Label: "A", Min: math.MinInt64, Max: math.MaxInt64}, {Label: "B", Q1: 5, Q3: 2}}}, chartW, chartH},
	}
	for _, e := range complexCharts() {
		cases["gallery "+e.Name] = struct {
			c    templ.Component
			w, h int
		}{e.View, 1000, 1000} // the gallery's sizes vary with their rows; their numbers are whole
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { inView(t, html(t, ctx, tc.c), tc.w, tc.h) })
	}
}

// TestSankey: the nodes stand in their columns, the outer columns'
// labels outside them, a node too short for a label goes without, a flow
// leaving a total takes its target's colour, and the table lists the
// flows between nodes that exist, those not drawn too.
func TestSankey(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, sankeyExhibit().View)
	contains(t, got, `text-anchor="end">Opening balance <tspan class="erp-chart-value">412K</tspan>`, `class="erp-flow c-neg"`, `class="erp-flow c-pos"`,
		`aria-label="Customer receipts → Bank: 1,284,330.00 AED"`, "<td>Supplier payments</td>", "View as table")
	s := Sankey{Title: Raw("Flows"), Source: Raw("From"), Target: Raw("To"), Series: Raw("Amount"),
		Nodes: []SankeyNode{{Label: "Big"}, {Label: "Tiny"}, {Label: "A middle stage with a long name", Column: 1}, {Label: "End", Column: 2}},
		Links: []SankeyLink{{From: 0, To: 2, Value: 1_000_000}, {From: 1, To: 2, Value: 1}, {From: 2, To: 3, Value: 1_000_001}, {From: 3, To: 0, Value: 9}, {From: 9, To: 0, Value: 9}}}
	got = html(t, ctx, s)
	contains(t, got, `>A middle stag… <tspan`, `>End <tspan`, `aria-label="Tiny: 1"`, "<td>End</td><td>Big</td>")
	lacks(t, got, `>Tiny <tspan`)
	s.Nodes[2].Unvalued, s.Links[1].Note = true, Raw("In the items table")
	got = html(t, ctx, s)
	contains(t, got, `aria-label="A middle stage with a long name" data-tip="A middle stage with a long name">`, `>A middle stag…</text>`,
		`aria-label="Tiny → A middle stage with a long name: In the items table"`, "<td>In the items table</td>")
	lacks(t, got, `>A middle stag… <tspan`)
	if Sum(math.MaxInt64, -3, 5) != signedLimit {
		t.Errorf("Sum beyond the limit: got %d, want %d", Sum(math.MaxInt64, -3, 5), int64(signedLimit))
	}
}

// TestTreemap: the parts are laid out largest first, a large one
// labelled in the ink that reads on its colour, a small one not; a part
// at or below zero is not drawn but is in the table with its share.
func TestTreemap(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, treemapExhibit().View)
	contains(t, got, `<text class="ink-c1"`, `>Gulf Steel Trading<tspan`, `aria-label="Gulf Steel Trading: 1,284,330.00 AED · 42.5%"`,
		"<td>Credit only supplier</td><td>", "<td>0.0%</td>")
	lacks(t, got, `aria-label="Credit only supplier`)
	whole := Treemap{Title: Raw("T"), Share: Raw("Share"), Items: []Datum{{Label: "A", Value: 10}}, Whole: 40}
	contains(t, html(t, ctx, whole), `aria-label="A: 10 · 25.0%"`, "<td>25.0%</td>")
	whole.Share = Msg{}
	contains(t, html(t, ctx, whole), `aria-label="A: 10"`)
	if got := split([]int64{3, 1}, rect{w: 100, h: 400}, nil); got[0] != (rect{w: 100, h: 300}) || got[1] != (rect{y: 300, w: 100, h: 100}) {
		t.Errorf("a tall rectangle: got %v, want it cut across its height", got)
	}
}

// TestDonut: a segment per part with its share, the legend naming each
// with its exact value, the whole in the middle; a part at zero has a
// legend row but no segment.
func TestDonut(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, donutExhibit().View)
	contains(t, got, `stroke-dasharray="763 1000" stroke-dashoffset="0"`, `stroke-dashoffset="-767"`,
		`>On contract <tspan class="erp-chart-value">2,318,400.00 AED</tspan> 76.7%</text>`, `>3M</text>`, "<td>23.2%</td>")
	d := Donut{Title: Raw("D"), Series: Raw("Receipts"), Items: []Datum{{Label: "On time", Value: 9}, {Label: "Late"}, {Label: "1"}, {Label: "2"}, {Label: "3"},
		{Label: "4"}, {Label: "5"}, {Label: "6"}, {Label: "7"}, {Label: "8"}}}
	got = html(t, ctx, d)
	contains(t, got, `viewBox="0 0 640 264"`, `>Late <tspan class="erp-chart-value">0</tspan> 0.0%</text>`)
	if n := strings.Count(got, `class="erp-ring`); n != 1 {
		t.Errorf("segments: got %d, want 1", n)
	}
	got = html(t, ctx, Donut{Title: Raw("D"), Share: Raw("Share"), Items: []Datum{{Label: "A", Value: 10}, {Label: "B", Value: 10}}, Whole: 40})
	contains(t, got, `>A <tspan class="erp-chart-value">10</tspan> 25.0%</text>`, `>40</text>`, "<td>25.0%</td>")
}

// TestFunnel: a bar per step with its share of the first, a band between
// two; a later step above the first says more than 100%, and a first step
// at zero says no share at all.
func TestFunnel(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, funnelExhibit().View)
	contains(t, got, `>1,240 · 100.0%</text>`, `>812 · 65.4%</text>`, `<path class="erp-area c1"`, "<td>65.4%</td>")
	got = html(t, ctx, Funnel{Title: Raw("F"), Share: Raw("Of the first"), Steps: []Datum{{Label: "A", Value: 10}, {Label: "B", Value: 15}}})
	contains(t, got, `>15 · 150.0%</text>`)
	got = html(t, ctx, Funnel{Title: Raw("F"), Share: Raw("Of the first"), Steps: []Datum{{Label: "A"}, {Label: "B", Value: 3}}})
	contains(t, got, `aria-label="B: 3"`)
	lacks(t, got, "Of the first")
}

// TestBullet: a bar and a target mark per row, a row without a target
// without the mark and with a dash in the table.
func TestBullet(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, bulletExhibit().View)
	contains(t, got, `aria-label="Supplier 100003: Observed 21 · Planned 14"`, `aria-label="Supplier 100005: Observed 16"`, `class="erp-target"`,
		"<td>Supplier 100005</td><td")
	if n := strings.Count(got, `class="erp-target"`); n != 4 {
		t.Errorf("target marks: got %d, want 4", n)
	}
}

// TestScatter: a dot per point, the zero lines as baselines, the measures
// named on their axes, each point's two values in its tooltip.
func TestScatter(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, scatterExhibit().View)
	contains(t, got, `aria-label="Oasis Hotels: Net revenue 418,250 · Margin (36,900)"`, `class="erp-baseline"`, `>Net revenue</text>`, `>Margin</text>`,
		`aria-label="Gulf Retail: Net revenue 1,284,330.00 AED · Margin 412,000"`)
	a := signedAxis{step: 10, up: 2, down: 2}
	for v, want := range map[int64]int{-20: 0, 0: 50, 20: 100, math.MaxInt64: 100, math.MinInt64: 0} {
		if got := a.offset(v, 100); got != want {
			t.Errorf("offset of %d: got %d, want %d", v, got, want)
		}
	}
}

// TestGantt: a bar per row on a time axis of months or years, today's
// line, an end before its start drawn as one day, the states in the
// tooltip and the table only when the rows have them.
func TestGantt(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, ganttExhibit().View)
	contains(t, got, `class="erp-today"`, ">2024</text>", `aria-label="LS-0003 Vehicles: 2023-03-01 – 2026-02-28 · Ended"`, `class="c-total"`,
		`<time translate="no">2026-02-28</time></td><td>Ended</td>`)
	day0 := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	g := Gantt{Title: Raw("G"), Category: Raw("Row"), Start: Raw("From"), End: Raw("To"), Rows: []GanttBar{{Label: "Back to front", Start: day0, End: day0.AddDate(0, 0, -3)},
		{Label: "Later", Start: day0.AddDate(0, 1, 0), End: day0.AddDate(0, 14, 0)}}}
	got = html(t, ctx, g)
	contains(t, got, ">2026-04</text>", `aria-label="Back to front: 2026-03-10 – 2026-03-07"`)
	lacks(t, got, "erp-today", ">2026-05</text>", "<th>State")
	if got := ticks(day0, day0.AddDate(0, 0, 10)); len(got) != 0 {
		t.Errorf("ten days of one month: got %v, want no mark", got)
	}
}

// TestBoxPlot: a box per group with its whiskers and median, the five
// values in its tooltip and the table.
func TestBoxPlot(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, boxPlotExhibit().View)
	contains(t, got, `aria-label="100003: Lowest 10 · Lower quartile 14 · Median 18 · Upper quartile 25 · Highest 40"`, `class="erp-median"`,
		"<th", "Upper quartile")
	many := BoxPlot{Title: Raw("B"), Boxes: make([]Box, 30)}
	if n := strings.Count(html(t, ctx, many), `<text x="`); n >= 30+5 {
		t.Errorf("axis labels of thirty boxes: got %d texts, want every other label left out", n)
	}
}

// TestFigureHelpers: shares stay within their room, a label is cut to
// its room, and a percentage is in the locale's digits.
func TestFigureHelpers(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		v, all int64
		size   int
		want   int
	}{
		"half": {5, 10, 100, 50}, "beyond": {20, 10, 100, 100}, "zero total": {5, 0, 100, 0}, "negative": {-5, 10, 100, 0}, "no room": {5, 10, 0, 0},
		"largest": {math.MaxInt64, math.MaxInt64, 640, 640},
	} {
		t.Run(name, func(t *testing.T) {
			if got := share(tc.v, tc.all, tc.size); got != tc.want {
				t.Errorf("share: got %d, want %d", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		v, all int64
		want   string
	}{{1, 3, "33.3%"}, {3, 1, "300.0%"}, {math.MaxInt64, 1, "100,000,000.0%"}, {1, 0, "0.0%"}} {
		if got := percent(ctx, tc.v, tc.all); got != tc.want {
			t.Errorf("percent of %d in %d: got %q, want %q", tc.v, tc.all, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{{"Short", 10, "Short"}, {"A long name", 5, "A lo…"}, {"Any", 1, ""}} {
		if got := clip(tc.in, tc.n); got != tc.want {
			t.Errorf("clip %q to %d: got %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
	if got := total(math.MaxInt64, math.MaxInt64, -3); got != signedLimit {
		t.Errorf("total beyond the limit: got %d, want %d", got, signedLimit)
	}
	if got := fill(ChartPositive, 3) + " " + fill("", 9) + " " + ink("c-total"); got != "c-pos c2 ink-total" {
		t.Errorf("fill and ink: got %q", got)
	}
	cancelledRefused(t, sankeyExhibit().View)
}
