package ds

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"
)

// SankeyNode is a stage of a Sankey: its name, its column from the
// start (0) and its colour.
type SankeyNode struct {
	Label  string
	Column int
	Tone   string // "": the node's place among the categorical colours; ChartPositive, ChartNegative or ChartTotal
	Exact  Amount // what the node's tooltip says it holds; without a value, the whole number of its larger side
	// Unvalued: the node's size is only what the drawing makes of its
	// flows (whole units added up), no figure of the screen's, so it says
	// its name alone, never a value.
	Unvalued bool
}

// SankeyLink is a flow from one node to a node of a later column, by
// their places in Nodes.
type SankeyLink struct {
	From, To int
	Value    int64  // whole units; a flow at or below zero is not drawn, the table says it
	Exact    Amount // the exact value as the tooltip and the table say it; without a value, the whole number
	Note     Msg    // said by the tooltip and the table in place of a value: a flow drawn from parts added up, shown exactly elsewhere
}

// Sankey shows how quantities flow from stages on the start side to
// stages on the end side (cash in through the bank to cash out): a bar
// per node as tall as the larger of what flows into and out of it, and a
// band per flow as wide as its value. Every node and flow is named and
// valued; a link's band takes the colour of the node it leaves, or, when
// that is a total, of the node it reaches.
type Sankey struct {
	Title, Sub     Msg
	Source, Target Msg // the table's columns: "From", "To"
	Series         Msg // what flows: "Amount"
	Nodes          []SankeyNode
	Links          []SankeyLink
	Span           int
}

// The Sankey's geometry: room for the labels on both sides.
const (
	sankeyW, sankeyH = 640, 320
	sankeyLabel      = 150 // the room on each side for the outer columns' labels
	sankeyNode       = 12  // a node's width
	sankeyGap        = 10  // between the nodes of a column
	sankeyMin        = 2   // a node's least height, so that a small one stays visible
	sankeyText       = 12  // the least height of a node that is labelled
)

// Render draws the Sankey; without a flow above zero between two nodes,
// nothing.
func (s Sankey) Render(ctx context.Context, w io.Writer) error {
	if !s.drawable() {
		return nil
	}
	return draw(ctx, w, figure(s.Span, s.Title, s.Sub, plot(s.svg), s.table()))
}

// drawable reports whether a flow above zero joins two nodes, the second
// in a later column.
func (s Sankey) drawable() bool {
	for _, l := range s.Links {
		if s.valid(l) {
			return true
		}
	}
	return false
}

// valid reports whether the link is drawn: its nodes exist, it goes to a
// later column and its value is above zero.
func (s Sankey) valid(l SankeyLink) bool {
	n := len(s.Nodes)
	return l.Value > 0 && l.From >= 0 && l.From < n && l.To >= 0 && l.To < n && s.Nodes[l.From].Column < s.Nodes[l.To].Column
}

// sankeyLayout is where each node stands: its column's x, its top and
// height, and how much of it the flows drawn so far take on each side.
type sankeyLayout struct {
	x, y, h, in, out []int
	value            []int64
	scale            int64 // the largest column's total
	room             int   // the height that total is drawn in
}

// layout stacks each column's nodes from the top, in the order given, at
// one scale for all columns: the fullest column fills the height.
func (s Sankey) layout() sankeyLayout {
	n := len(s.Nodes)
	l := sankeyLayout{x: make([]int, n), y: make([]int, n), h: make([]int, n), in: make([]int, n), out: make([]int, n), value: make([]int64, n)}
	ins, outs := make([]int64, n), make([]int64, n)
	for _, k := range s.Links {
		if s.valid(k) {
			outs[k.From], ins[k.To] = total(outs[k.From], k.Value), total(ins[k.To], k.Value)
		}
	}
	last, count, sums := 0, map[int]int{}, map[int]int64{}
	for i, node := range s.Nodes {
		l.value[i] = max(ins[i], outs[i])
		last = max(last, node.Column)
		count[node.Column]++
		sums[node.Column] = total(sums[node.Column], l.value[i])
	}
	most := 0
	for c, k := range count {
		most, l.scale = max(most, k), max(l.scale, sums[c])
	}
	l.room = sankeyH - 2*plotTop - (sankeyGap+sankeyMin)*most
	top := map[int]int{}
	for i, node := range s.Nodes {
		l.x[i] = sankeyLabel + (sankeyW-2*sankeyLabel-sankeyNode)*node.Column/max(1, last)
		l.y[i], l.h[i] = plotTop+top[node.Column], share(l.value[i], l.scale, l.room)+sankeyMin
		top[node.Column] += l.h[i] + sankeyGap
	}
	return l
}

// svg draws the flows under the nodes.
func (s Sankey) svg(ctx context.Context, b *strings.Builder) {
	l := s.layout()
	openSVG(ctx, b, sankeyW, sankeyH, s.Title)
	for _, k := range s.Links {
		if s.valid(k) {
			s.band(ctx, b, &l, k)
		}
	}
	last := 0
	for _, node := range s.Nodes {
		last = max(last, node.Column)
	}
	for i, node := range s.Nodes {
		s.node(ctx, b, l, i, node.Column == 0, node.Column == last)
	}
	b.WriteString(`</svg>`)
}

// band draws a flow as a band from its node's end side to its target's
// start side, below the flows drawn before it on both.
func (s Sankey) band(ctx context.Context, b *strings.Builder, l *sankeyLayout, k SankeyLink) {
	from, to := s.Nodes[k.From], s.Nodes[k.To]
	width := share(k.Value, l.scale, l.room)
	x0, x1 := l.x[k.From]+sankeyNode, l.x[k.To]
	y0, y1 := l.y[k.From]+l.out[k.From], l.y[k.To]+l.in[k.To]
	l.out[k.From] += width
	l.in[k.To] += width
	color := fill(from.Tone, k.From)
	if from.Tone == ChartTotal {
		color = fill(to.Tone, k.To)
	}
	mid := (x0 + x1) / 2
	says := SignedPoint{Value: k.Value, Exact: k.Exact}.exact(ctx)
	if !k.Note.Empty() {
		says = k.Note.String(ctx)
	}
	openMark(b, from.Label+" → "+to.Label, says)
	fmt.Fprintf(b, `<path class="erp-flow %s" d="M%d,%dC%d,%d %d,%d %d,%dV%dC%d,%d %d,%d %d,%dZ"/></g>`,
		color, x0, y0, mid, y0, mid, y1, x1, y1, y1+width, mid, y1+width, mid, y0+width, x0, y0+width)
}

// node draws a node and, where it is tall enough, its name and value:
// the first column's before it, every other's after it.
func (s Sankey) node(ctx context.Context, b *strings.Builder, l sankeyLayout, i int, first, last bool) {
	node := s.Nodes[i]
	says := ""
	if !node.Unvalued {
		says = SignedPoint{Value: l.value[i], Exact: node.Exact}.exact(ctx)
	}
	openMark(b, node.Label, says)
	fmt.Fprintf(b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d"/></g>`, fill(node.Tone, i), l.x[i], l.y[i], sankeyNode, l.h[i])
	if l.h[i] < sankeyText {
		return
	}
	x, anchor, room := l.x[i]+sankeyNode+6, "start", 22
	switch {
	case first:
		x, anchor = l.x[i]-6, "end"
	case !last:
		room = 14 // a middle column's label runs over the flows: keep it short
	}
	value := ""
	if !node.Unvalued {
		value = ` <tspan class="erp-chart-value">` + Compact(l.value[i]) + `</tspan>`
	}
	fmt.Fprintf(b, `<text class="erp-chart-name" x="%d" y="%d" text-anchor="%s">%s%s</text>`,
		x, l.y[i]+l.h[i]/2+labelDrop, anchor, templ.EscapeString(clip(node.Label, room)), value)
}

// table is every flow as a row: from, to and its value, or its note.
func (s Sankey) table() Table {
	t := Table{Caption: s.Title, Density: "compact", Columns: []Column{{Label: s.Source}, {Label: s.Target}, {Label: s.Series, Numeric: true}}}
	n := len(s.Nodes)
	for _, k := range s.Links {
		if k.From < 0 || k.From >= n || k.To < 0 || k.To >= n {
			continue
		}
		cell := SignedPoint{Value: k.Value, Exact: k.Exact}.cell()
		if !k.Note.Empty() {
			cell = k.Note
		}
		t.Rows = append(t.Rows, Row{Cells: []templ.Component{Raw(s.Nodes[k.From].Label), Raw(s.Nodes[k.To].Label), cell}})
	}
	return t
}

// sankeyExhibit is the gallery's entry: a month's cash, from the opening
// balance and the receipts through the bank to the payments and the
// closing balance.
func sankeyExhibit() Exhibit {
	nodes := []SankeyNode{{Label: "Opening balance", Tone: ChartTotal}, {Label: "Customer receipts", Tone: ChartPositive},
		{Label: "Other receipts", Tone: ChartPositive}, {Label: "Bank", Column: 1, Tone: ChartTotal},
		{Label: "Supplier payments", Column: 2, Tone: ChartNegative}, {Label: "Salaries", Column: 2, Tone: ChartNegative},
		{Label: "Taxes", Column: 2, Tone: ChartNegative}, {Label: "Closing balance", Column: 2, Tone: ChartTotal}}
	links := []SankeyLink{{From: 0, To: 3, Value: 412_000}, {From: 1, To: 3, Value: 1_284_330, Exact: Money("1284330.00", "AED")},
		{From: 2, To: 3, Value: 96_500}, {From: 3, To: 4, Value: 905_000}, {From: 3, To: 5, Value: 388_000},
		{From: 3, To: 6, Value: 121_830}, {From: 3, To: 7, Value: 378_000}}
	return Exhibit{"Sankey", Sankey{Title: Raw("Cash flow"), Sub: Raw("December 2026, AED"), Source: Raw("From"), Target: Raw("To"),
		Series: Raw("Amount"), Nodes: nodes, Links: links, Span: 12}}
}
