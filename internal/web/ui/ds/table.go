package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Sort directions of a column, as aria-sort says them.
const (
	Ascending  = "ascending"
	Descending = "descending"
)

// Column is one column of a table. Numbers, amounts and dates-as-numbers
// are Numeric: they and their header align to the end, in tabular figures.
type Column struct {
	Label   Msg
	Numeric bool
	Sort    string // the address that sorts by this column; "": not sortable
	Sorted  string // Ascending or Descending when the table is sorted by it
	Hidden  bool   // a header for assistive technology alone (a column of actions)
}

// Row is one row: a cell per column. With Href the first cell, which
// identifies the row (a document number), is the link to it. One status
// tag per row, never colour on the row.
type Row struct {
	Cells    []templ.Component
	Href     string
	Selected bool
}

// Table is the data table: the centre of most screens. Empty is shown in
// its frame when there are no rows (an Empty that says why and the way
// on); Foot totals the whole result, not the page.
type Table struct {
	Caption    Msg // what the table lists, for assistive technology
	Columns    []Column
	Rows       []Row
	Foot       []templ.Component
	Empty      templ.Component
	Density    string // "", "compact" (line items, journals), "relaxed"
	Zebra      bool   // wide read-only reports alone
	Pagination Pagination
}

// Render draws the table in its frame, with its pagination; a table
// without columns (a list that could not be read) draws nothing.
func (t Table) Render(ctx context.Context, w io.Writer) error {
	if len(t.Columns) == 0 {
		return nil
	}
	return draw(ctx, w, t.view())
}

// frame is the table's frame. A table with rows scrolls sideways in it
// on a narrow screen, so the frame takes the keyboard's focus (WCAG
// 2.1.1, axe's scrollable-region-focusable: a table without a link in it
// could not be scrolled otherwise); a captioned one is a region named as
// the table is.
func (t Table) frame(ctx context.Context) templ.Attributes {
	a := class("erp-table-wrap")
	if len(t.Rows) == 0 {
		return a
	}
	a["tabindex"] = "0"
	if !t.Caption.Empty() {
		a["role"], a["aria-label"] = "region", t.Caption.String(ctx)
	}
	return a
}

func (t Table) attrs() templ.Attributes {
	zebra := ""
	if t.Zebra {
		zebra = "erp-table--zebra"
	}
	return class("erp-table", mod("erp-table", t.Density), zebra)
}

func (t Table) body() templ.Component {
	if len(t.Rows) == 0 {
		return slot(t.Empty)
	}
	return t.table()
}

func (t Table) foot() templ.Component { return when(len(t.Foot) > 0, t.footRow()) }

// numeric is the class of the i-th column's cells.
func (t Table) numeric(i int) templ.Attributes {
	if i < len(t.Columns) && t.Columns[i].Numeric {
		return class("erp-num")
	}
	return templ.Attributes{}
}

func (c Column) attrs() templ.Attributes {
	a := templ.Attributes{"scope": "col"}
	if c.Numeric {
		a["class"] = "erp-num"
	}
	if c.Sorted != "" {
		a["aria-sort"] = c.Sorted
	}
	return a
}

func (c Column) head() templ.Component {
	switch {
	case c.Hidden:
		return srOnly(c.Label)
	case c.Sort == "":
		return c.Label
	}
	return sortLink(c)
}

func (c Column) arrow() templ.Component {
	switch c.Sorted {
	case Ascending:
		return Glyph{Name: "arrow-sort-up", Small: true}
	case Descending:
		return Glyph{Name: "arrow-sort-down", Small: true}
	}
	return Glyph{Name: "arrow-sort", Small: true}
}

func (r Row) attrs() templ.Attributes {
	if r.Selected {
		return templ.Attributes{"aria-selected": "true"}
	}
	return templ.Attributes{}
}

// cell is the row's i-th cell: the first one the link to the row.
func (r Row) cell(i int) templ.Component {
	if i == 0 && r.Href != "" {
		return rowLink(r.Href, slot(r.Cells[i]))
	}
	return slot(r.Cells[i])
}

// Total is one line under a document's lines: a subtotal, a tax, or the
// document's total (Grand).
type Total struct {
	Label Msg
	Value templ.Component
	Grand bool
}

// LineItems are a document's lines: a compact table, the totals under it
// at the end, and what belongs below (an "Add line" button, a line's
// error).
type LineItems struct {
	Table  Table
	Totals []Total
	Below  templ.Component
}

// Render draws the lines.
func (l LineItems) Render(ctx context.Context, w io.Writer) error {
	l.Table.Density = "compact"
	return draw(ctx, w, l.view())
}

func (l LineItems) totals() templ.Component { return when(len(l.Totals) > 0, totals(l.Totals)) }

func (t Total) attrs() templ.Attributes {
	if t.Grand {
		return class("erp-total")
	}
	return templ.Attributes{}
}

// wrap makes the table's frame, which scrolls sideways on a narrow
// screen, a region a keyboard reaches and scrolls (WCAG 2.1.1): a table
// without a link or a button in it has nothing else to focus. A table
// without a caption has no name to give the region.
func (t Table) wrap(ctx context.Context) templ.Attributes {
	if t.Caption.Empty() {
		return templ.Attributes{}
	}
	return templ.Attributes{"role": "region", "tabindex": "0", "aria-label": t.Caption.String(ctx)}
}

// caption names the table.
func (t Table) caption(ctx context.Context) templ.Attributes {
	if t.Caption.Empty() {
		return templ.Attributes{}
	}
	return templ.Attributes{"aria-label": t.Caption.String(ctx)}
}

// sortLabel names what following a sortable header does.
func (c Column) sortLabel(ctx context.Context) templ.Attributes {
	return templ.Attributes{"class": "erp-th-sort", "href": href(c.Sort), "title": i18n.T(ctx, i18n.DSSortBy, c.Label.String(ctx))}
}
