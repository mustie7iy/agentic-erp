package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Parked is the manual journal entries waiting to be posted, people's
// and agents' proposals, by status (ADR-0052 §2, T73h), with the way to a
// new entry and to the journal: a list of the design system (ADR-0085).
func Parked(s Shell, l ParkedList) templ.Component {
	return Screen(s, parkedListPage(l))
}

// parkedListPage fills the list: the statuses as the header's tabs, who
// parked the entries as the table's toolbar, both links keeping the other.
func parkedListPage(l ParkedList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.JournalTitle), Sub: ds.M(i18n.JournalLead), Actions: parkedListActions(l),
			Tabs: ds.Tabs{Label: ds.M(i18n.InvoicesStatusNav), Items: journalTabs(l.Tabs)}},
	}
	if len(l.Kinds) > 0 {
		p.Toolbar.Start = ds.Tabs{Label: ds.M(i18n.ParkedKindNav), Items: journalTabs(l.Kinds)}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ParkedRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = parkedTable(l)
	}
	return p
}

// parkedListActions are the way to a new entry, the page's one primary
// action, and to the journal, each for a person who may.
func parkedListActions(l ParkedList) templ.Component {
	var actions []templ.Component
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.NewEntryButton), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	if l.Entries != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.EntriesLink), Href: l.Entries})
	}
	if actions == nil {
		return nil
	}
	return ds.Group(actions...)
}

// journalTabs are tabs as links, each keeping the list's other choices.
func journalTabs(tabs []StatusTab) []ds.Tab {
	out := make([]ds.Tab, 0, len(tabs))
	for _, t := range tabs {
		out = append(out, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// parkedTable is a page of parked entries. Their texts are data, an
// agent's perhaps: escaped, and never an attribute htmx reads. The
// company and the debits are columns when an entry of the page has them
// (a company that could not be named, amounts that do not sum).
func parkedTable(l ParkedList) ds.Table {
	companies, debits := false, false
	for _, r := range l.Rows {
		companies, debits = companies || r.Company != "", debits || r.Debits != nil
	}
	cols := journalColumns{{Label: ds.M(i18n.ParkedTitle)}, {Label: ds.M(i18n.ParkedStatus)}}
	cols = cols.when(companies, ds.Column{Label: ds.M(i18n.InvoiceCompany)})
	cols = append(cols, ds.Column{Label: ds.M(i18n.EntryHeaderText)})
	cols = cols.when(debits, ds.Column{Label: ds.M(i18n.EntryDebits), Numeric: true})
	cols = append(cols, ds.Column{Label: ds.M(i18n.EntryLineCount), Numeric: true}, ds.Column{Label: ds.M(i18n.ParkedBy)},
		ds.Column{Label: ds.M(i18n.ParkedAt)}, ds.Column{Label: ds.M(i18n.ParkedOwner)})
	t := ds.Table{Caption: ds.M(i18n.ParkedListLabel), Columns: cols, Empty: ds.Empty{Icon: "book-open", Title: ds.M(i18n.ParkedEmpty)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		var owner templ.Component = ds.Dash
		if r.Unowned {
			owner = ds.Tag{Label: ds.M(i18n.ParkedNoOwner), Tone: ds.Info}
		}
		cells := journalCells{ds.M(i18n.ParkedCardTitle, r.DocType, isoDate(r.Posting)), parkedStatus(r.Status)}
		cells = cells.when(companies, ds.OrDash(r.Company))
		cells = append(cells, ds.OrDash(r.Header))
		cells = cells.when(debits, journalAmount(r.Debits))
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, ds.Raw(strconv.Itoa(r.Lines)),
			ds.Principal{Name: r.CreatedBy.Text, Agent: r.CreatedBy.Agent}, ds.Date(r.Created.UTC()), owner)})
	}
	return t
}

// journalColumns and journalCells are a table's columns and a row's
// cells, built with the ones a page of entries has.
type (
	journalColumns []ds.Column
	journalCells   []templ.Component
)

func (c journalColumns) when(on bool, col ds.Column) journalColumns {
	if !on {
		return c
	}
	return append(c, col)
}

func (c journalCells) when(on bool, cell templ.Component) journalCells {
	if !on {
		return c
	}
	return append(c, cell)
}

// parkedStatus is a parked entry's status: a tag whose word says it.
func parkedStatus(l Label) ds.Tag { return ds.Tag{Label: labelMsg(l), Tone: parkedTone(l)} }

// parkedTone is the tone of a parked entry's status.
func parkedTone(l Label) string {
	switch l.Key {
	case i18n.ParkedStatusPosted:
		return ds.Success
	case i18n.ParkedStatusPending:
		return ds.Warning
	case i18n.ParkedStatusParked:
		return ds.Info
	default: // rejected, cancelled, or a status the catalog does not name
		return ds.Neutral
	}
}

// journalAmount is an entry's amount with its currency as the API gives
// them, or the dash when the lines' amounts could not be summed.
func journalAmount(m *Money) templ.Component {
	if m == nil {
		return ds.Dash
	}
	return ds.Money(m.Amount, m.Currency)
}
