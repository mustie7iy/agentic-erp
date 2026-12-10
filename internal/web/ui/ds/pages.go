package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// The four page templates. A screen fills one with its data and puts it
// in the shell (ui.Screen); it writes no markup and no class of its own.
// Notice is the place of the page's messages (a Message, or several in a
// Group): what was done, what was refused, what the person should know.

// ListPage is a list: the header with the title and the primary action,
// the filters, the toolbar of the table's actions, and the table with its
// pagination. Most screens are this.
type ListPage struct {
	Header  PageHeader
	Notice  templ.Component
	Filters FilterBar
	Toolbar Toolbar
	Table   Table
}

// Render draws the list page.
func (p ListPage) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

// DocumentPage is one document: the header with its number, status, key
// facts and tabs; the chosen tab's content (Body, then its Lines); and
// beside it the approval waiting for the person and the document's
// history.
type DocumentPage struct {
	Header   PageHeader
	Notice   templ.Component
	Body     templ.Component
	Lines    *LineItems
	Approval *Approval
	Timeline Timeline
	// History titles the timeline.
	History Msg
}

// Render draws the document page.
func (p DocumentPage) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

func (p DocumentPage) lines() templ.Component {
	if p.Lines == nil {
		return templ.NopComponent
	}
	return *p.Lines
}

func (p DocumentPage) approval() templ.Component {
	if p.Approval == nil {
		return templ.NopComponent
	}
	return *p.Approval
}

func (p DocumentPage) history() templ.Component {
	return when(len(p.Timeline) > 0, Card{Title: p.History, Body: p.Timeline})
}

func (p DocumentPage) aside() templ.Component {
	return when(p.Approval != nil || len(p.Timeline) > 0, documentAside(p))
}

// FormPage is a form on its own page: the header, then the form with its
// error summary, sections and actions.
type FormPage struct {
	Header PageHeader
	Notice templ.Component
	Form   Form
}

// Render draws the form page.
func (p FormPage) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

// DashboardPage is an overview: stat tiles first, then cards (lists of
// what waits, charts) on the twelve-column grid, each with its Span.
type DashboardPage struct {
	Header PageHeader
	Notice templ.Component
	Tiles  []Stat
	Cards  []templ.Component
}

// Render draws the dashboard page.
func (p DashboardPage) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

// tile is the i-th tile, a quarter of the row unless it says otherwise.
func (p DashboardPage) tile(i int) Stat {
	t := p.Tiles[i]
	if t.Span == 0 {
		t.Span = 3
	}
	return t
}
