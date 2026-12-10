package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// Kinds of a statement's line besides a plain one: a section's subtotal,
// and a total that closes the statement or a part of it.
const (
	Subtotal   = "subtotal"
	GrandTotal = "total"
)

// StatementLine is one line of a financial statement: what it is (an
// account, a subtotal's name) and its figure in each column. Level
// indents it under its section (1) or under the line above it (2); Kind
// rules it off as a Subtotal or a GrandTotal. The figures are the
// server's: the component adds nothing up.
type StatementLine struct {
	Label  templ.Component
	Values []templ.Component
	Level  int
	Kind   string
}

// StatementSection is a part of a statement under its title (assets,
// revenue); without a title its lines stand alone, as the lines that
// close a statement do.
type StatementSection struct {
	Title Msg
	Lines []StatementLine
}

// Statement is a financial statement (a balance sheet, a profit and
// loss): one table whose sections each have a heading, indented lines and
// a subtotal, so its columns of figures line up from the first line to
// the last. Label heads the lines' column, Columns the figures'. It
// scrolls sideways inside its own frame on a narrow screen, as a Table
// does.
type Statement struct {
	Caption  Msg
	Label    Msg
	Columns  []Msg
	Sections []StatementSection
}

// Render draws the statement; one without sections draws nothing.
func (s Statement) Render(ctx context.Context, w io.Writer) error {
	if len(s.Sections) == 0 {
		return nil
	}
	return draw(ctx, w, s.view())
}

// frame is the statement's frame: it takes the keyboard's focus, since it
// scrolls sideways on a narrow screen (WCAG 2.1.1, as Table.frame), and
// is a region named as the statement is.
func (s Statement) frame(ctx context.Context) templ.Attributes {
	a := class("erp-table-wrap")
	a["tabindex"], a["role"], a["aria-label"] = "0", "region", s.Caption.String(ctx)
	return a
}

// span is a section's heading across every column.
func (s Statement) span() templ.Attributes {
	return templ.Attributes{"scope": "rowgroup", "colspan": strconv.Itoa(len(s.Columns) + 1)}
}

func (l StatementLine) attrs() templ.Attributes {
	if l.Kind == "" {
		return templ.Attributes{}
	}
	return class(mod("erp-statement", l.Kind))
}

// head are the attributes of the line's own heading: indented by its
// level.
func (l StatementLine) head() templ.Attributes {
	a := templ.Attributes{"scope": "row"}
	switch l.Level {
	case 0:
	case 1:
		a["class"] = "erp-statement-l1"
	default:
		a["class"] = "erp-statement-l2"
	}
	return a
}
