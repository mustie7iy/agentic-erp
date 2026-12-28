package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// EditCell is one field of an editable line: an input in a table's cell,
// named for assistive technology by its line and its column, with what is
// wrong with it said under the line and tied to it. With Check it is a
// checkbox that sends Value (a line left out); with Options a select of
// them (a storage location, a delivery: one of a few the line may name).
type EditCell struct {
	ID      string
	Name    string
	Value   string
	Error   Msg
	Numeric bool // an amount or a quantity: aligned to the end, tabular
	Code    bool // a code or a number: monospaced
	Check   bool
	Options []Option
	Pick    *Pick            // a pick list of codes (pick.go): a drop-down, a search, or typed by a person who may not read the list
	Attrs   templ.Attributes // more of the input's attributes: inputmode, list, hx-*
}

// choices are the options of a cell that is a select, which one with
// options of its own or a pick list's drop-down is: listed is false for
// an input.
func (c EditCell) choices() (options []Option, listed bool) {
	if c.Pick.mode() == PickList {
		return c.Pick.Options, true
	}
	return c.Options, len(c.Options) > 0
}

// EditLine is one line of an editable table: its name ("Line 2", the
// row's header), a cell for each column after the first, and what else is
// wrong with the line (a refusal that names no field of the form).
type EditLine struct {
	Head  Msg
	Cells []EditCell
	Notes []templ.Component
}

// wrong reports whether something is said under the line.
func (l EditLine) wrong() bool {
	for _, c := range l.Cells {
		if !c.Error.Empty() {
			return true
		}
	}
	return len(l.Notes) > 0
}

// EditLines are a document's lines as a form enters them: a compact table
// of inputs, a line a row, that scrolls sideways on its own where it is
// wider than the page. The first column names the line; each other column
// labels the inputs under it. Help says how the lines are typed and
// describes every input; Error is what is wrong with the lines as a whole.
// The section carries ID, so htmx can swap the lines alone.
type EditLines struct {
	ID      string
	Title   Msg
	Help    Msg
	Error   Msg
	Columns []Column
	Lines   []EditLine
}

// Render draws the lines.
func (l EditLines) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, l.view()) }

func (l EditLines) attrs() templ.Attributes {
	return merge(class("erp-edit-lines"), idAttr(l.ID))
}

func (l EditLines) help() templ.Component {
	return when(!l.Help.Empty(), fieldHelp(l.ID+"-help", l.Help))
}

func (l EditLines) problem() templ.Component {
	return when(!l.Error.Empty(), fieldError(l.ID+"-error", l.Error))
}

// caption names the table by the section's title.
func (l EditLines) caption(ctx context.Context) templ.Attributes {
	return merge(class("erp-table", "erp-table--compact"), templ.Attributes{"aria-label": l.Title.String(ctx)})
}

// columnID is the id of the i-th column's header; lineID of the n-th
// line's.
func (l EditLines) columnID(i int) string { return l.ID + "-c" + strconv.Itoa(i) }

func (l EditLines) lineID(n int) string { return l.ID + "-r" + strconv.Itoa(n+1) }

func (l EditLines) column(i int) templ.Attributes {
	return merge(l.Columns[i].attrs(), idAttr(l.columnID(i)))
}

func (l EditLines) head(n int) templ.Attributes {
	return templ.Attributes{"scope": "row", "id": l.lineID(n)}
}

// label is the label of the column over a line's i-th cell.
func (l EditLines) label(i int) Msg {
	if i+1 >= len(l.Columns) {
		return Msg{}
	}
	return l.Columns[i+1].Label
}

// named are what a cell's input and checkbox share: the id and name, and
// the line's and the column's headers as its accessible name.
func (l EditLines) named(n, i int) templ.Attributes {
	c := l.Lines[n].Cells[i]
	return templ.Attributes{"id": c.ID, "name": c.Name, "value": c.Value, "aria-labelledby": l.lineID(n) + " " + l.columnID(i+1)}
}

// input are the attributes of a cell's input, described by the lines'
// help and its own error.
func (l EditLines) input(n, i int) templ.Attributes {
	c := l.Lines[n].Cells[i]
	num, code, by := "", "", ""
	if c.Numeric {
		num = "erp-input--num"
	}
	if c.Code {
		code = "erp-input--code"
	}
	if !l.Help.Empty() {
		by = l.ID + "-help"
	}
	a := merge(class("erp-input", num, code), templ.Attributes{"type": "text"}, l.named(n, i))
	if !c.Error.Empty() {
		by, a["aria-invalid"] = classes(by, c.ID+"-error"), "true"
	}
	if c.Pick.mode() == PickTyped {
		by = classes(by, l.ID+"-unread")
	}
	if by != "" {
		a["aria-describedby"] = by
	}
	return merge(a, c.Pick.attrs(c.ID, c.Name), c.Attrs)
}

// unread is the hint, said once for the lines, of the lists the person
// may not read: a cell typed for that reason is described by it.
func (l EditLines) unread() templ.Component {
	for _, line := range l.Lines {
		for _, c := range line.Cells {
			if c.Pick.mode() == PickTyped {
				return c.Pick.unread(l.ID + "-unread")
			}
		}
	}
	return templ.NopComponent
}

// choose are the attributes of a cell's select: the input's but its type
// and value, which its options carry.
func (l EditLines) choose(n, i int) templ.Attributes {
	a := l.input(n, i)
	delete(a, "type")
	delete(a, "value")
	a["class"] = "erp-select"
	return a
}

// check are the attributes of a cell's checkbox.
func (l EditLines) check(n, i int) templ.Attributes {
	return merge(templ.Attributes{"type": "checkbox"}, l.named(n, i), l.Lines[n].Cells[i].Attrs)
}

// span is the cell under a line, across the table.
func (l EditLines) span() templ.Attributes {
	return templ.Attributes{"colspan": strconv.Itoa(len(l.Columns))}
}

// editLinesExhibit is the gallery's entry: a journal entry's two lines,
// the second with an amount to correct and a refusal of the line.
func editLinesExhibit() Exhibit {
	line := func(n int, account, amount string) EditLine {
		no := strconv.Itoa(n)
		return EditLine{Head: Raw("Line " + no), Cells: []EditCell{
			{ID: "gallery-line-" + no + "-account", Name: "line_account", Value: account, Code: true, Attrs: templ.Attributes{"list": "gallery-accounts"}},
			{ID: "gallery-line-" + no + "-amount", Name: "line_amount", Value: amount, Numeric: true, Attrs: templ.Attributes{"inputmode": "decimal"}},
			{ID: "gallery-line-" + no + "-remove", Name: "line_remove", Value: no, Check: true},
		}}
	}
	wrong := line(2, "100000", "12,00")
	wrong.Cells[1].Error = Raw("Enter the amount with a decimal point: 12.00.")
	wrong.Notes = []templ.Component{Raw("This line: the account is blocked for posting.")}
	lines := EditLines{ID: "gallery-lines", Title: Raw("Lines"), Help: Raw("Debit positive, credit negative."), Error: Raw("An entry has at least two lines."),
		Columns: []Column{{Label: Raw("Line")}, {Label: Raw("Account")}, {Label: Raw("Amount"), Numeric: true}, {Label: Raw("Leave out")}},
		Lines:   []EditLine{line(1, "520000", "12.00"), wrong}}
	return Exhibit{"EditLines", Group(lines, EditLines{ID: "gallery-lines-bare", Title: Raw("Lines"),
		Columns: []Column{{Label: Raw("Line")}}, Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{{ID: "gallery-bare", Name: "x", Error: Raw("Enter a value.")}}}}})}
}
