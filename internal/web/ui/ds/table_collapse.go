package ds

import (
	"context"
	"fmt"
	"strings"

	"github.com/a-h/templ"
)

// collapsed is the table without its columns of text that hold nothing
// on any of its rows (polish 2, ADR-0085 As built): a column such as "Why
// it is on hold" or "Entered by", empty for every invoice of a page, is
// not drawn, so the columns that say something have the room. A column
// that identifies the row (the first), a numeric one (a figure of a
// report is shown as nothing too), a sortable one (its header is how the
// list is sorted) and one the foot totals are kept. Each cell is drawn
// once, here, and the table draws what was drawn.
func (t Table) collapsed(ctx context.Context) (Table, error) {
	if len(t.Rows) == 0 {
		return t, nil
	}
	drawn := make([][]string, len(t.Rows))
	for i, r := range t.Rows {
		drawn[i] = make([]string, len(r.Cells))
		for j, c := range r.Cells {
			var b strings.Builder
			if err := slot(c).Render(ctx, &b); err != nil {
				return t, fmt.Errorf("ds: table cell: %w", err)
			}
			drawn[i][j] = b.String()
		}
	}
	keep := t.kept(drawn)
	out := t
	out.Columns, out.Rows, out.Foot = nil, make([]Row, len(t.Rows)), keptCells(t.Foot, keep)
	for j, c := range t.Columns {
		if keep[j] {
			out.Columns = append(out.Columns, c)
		}
	}
	for i, r := range t.Rows {
		cells := make([]templ.Component, 0, len(out.Columns))
		for j, html := range drawn[i] {
			if j >= len(keep) || keep[j] {
				cells = append(cells, templ.Raw(html))
			}
		}
		r.Cells = cells
		out.Rows[i] = r
	}
	return out, nil
}

// kept is, for each column, whether it is drawn.
func (t Table) kept(drawn [][]string) []bool {
	keep := make([]bool, len(t.Columns))
	for j, c := range t.Columns {
		keep[j] = j == 0 || c.Numeric || c.Sort != "" || (j < len(t.Foot) && t.Foot[j] != nil)
		for i := 0; !keep[j] && i < len(drawn); i++ {
			keep[j] = j < len(drawn[i]) && !blank(drawn[i][j])
		}
	}
	return keep
}

// keptCells are the foot's cells of the columns kept.
func keptCells(cells []templ.Component, keep []bool) []templ.Component {
	if cells == nil {
		return nil
	}
	out := make([]templ.Component, 0, len(cells))
	for j, c := range cells {
		if j >= len(keep) || keep[j] {
			out = append(out, c)
		}
	}
	return out
}

// blank reports whether a drawn cell shows nothing: no text but the dash,
// and no control, icon or picture.
func blank(html string) bool {
	for _, tag := range []string{"<svg", "<input", "<button", "<select", "<textarea", "<img"} {
		if strings.Contains(html, tag) {
			return false
		}
	}
	var text strings.Builder
	inTag := false
	for _, r := range html {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			text.WriteRune(r)
		}
	}
	s := strings.TrimSpace(text.String())
	return s == "" || s == Dash.Text
}
