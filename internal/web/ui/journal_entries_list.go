package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Entries is the journal: the posted entries of a company and ledger,
// filtered by the API's own filters (ADR-0052 §8), each linked to its
// page: a list of the design system (ADR-0085).
func Entries(s Shell, l EntryList) templ.Component {
	return Screen(s, entriesPage(l))
}

// entriesPage fills the list, under the parked entries in the page's
// breadcrumb.
func entriesPage(l EntryList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JournalTitle), Href: JournalPath}, {Label: ds.M(i18n.EntriesTitle)}},
			Title: ds.M(i18n.EntriesTitle), Sub: ds.M(i18n.EntriesLead)},
		Filters: entryFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.EntriesRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = entriesTable(l)
	}
	return p
}

// entryFilters are the journal's filters: a plain GET form, so a filtered
// journal is an address to keep or share. A choice that could not be
// listed is not offered.
func entryFilters(f EntryFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: EntriesPath}
	for _, c := range []struct {
		id, name string
		label    i18n.Key
		listed   bool
		options  []ds.Option
	}{
		{"entries-company", FieldCompany, i18n.FilterCompany, f.Companies != nil, options(f.Companies)},
		{"entries-ledger", FieldLedger, i18n.PeriodLedger, f.Ledgers != nil, options(f.Ledgers)},
		{"entries-cost-center", FieldCostCenter, i18n.EntryLineCostCenter, f.CostCenters != nil, centerOptions(f.CostCenters)},
		{"entries-profit-center", FieldProfitCenter, i18n.EntryLineProfitCenter, f.ProfitCenters != nil, centerOptions(f.ProfitCenters)},
	} {
		if c.listed {
			bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: c.id, Name: c.name, Label: ds.M(c.label), Options: c.options})
		}
	}
	typed := templ.Attributes{"translate": "no"}
	from := ds.Field{Kind: ds.DateField, ID: "entries-from", Name: FieldPostingDateFrom, Label: ds.M(i18n.EntriesFrom), Help: ds.M(i18n.FilterDateHint),
		Value: f.From, Attrs: typed}
	if f.FromError != "" {
		from.Error = ds.M(f.FromError)
	}
	to := ds.Field{Kind: ds.DateField, ID: "entries-to", Name: FieldPostingDateTo, Label: ds.M(i18n.EntriesTo), Help: ds.M(i18n.FilterDateHint),
		Value: f.To, Attrs: typed}
	if f.ToError != "" {
		to.Error = ds.M(f.ToError)
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "entries-number", Name: FieldDocumentNumber, Label: ds.M(i18n.FilterNumber),
		Help: ds.M(i18n.EntriesNumberHint), Value: f.Number, Code: true, Attrs: typed}, from, to)
	return bar
}

// centerOptions are a company's centers by code, any of them first:
// chosen when none is.
func centerOptions(centers []Option) []ds.Option {
	out := []ds.Option{{Label: ds.M(i18n.EntriesAnyCenter), Selected: true}}
	for _, o := range centers {
		if o.Selected {
			out[0].Selected = false
		}
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected})
	}
	return out
}

// entriesTable is a page of posted entries; a header text is data. The
// debits are a column when an entry of the page has them.
func entriesTable(l EntryList) ds.Table {
	debits := false
	for _, r := range l.Rows {
		debits = debits || r.Debits != nil
	}
	cols := journalColumns{{Label: ds.M(i18n.FilterNumber)}, {Label: ds.M(i18n.EntryDocType)}, {Label: ds.M(i18n.EntryPostingDate)},
		{Label: ds.M(i18n.EntryHeaderText)}}
	cols = cols.when(debits, ds.Column{Label: ds.M(i18n.EntryDebits), Numeric: true})
	t := ds.Table{Caption: ds.M(i18n.EntriesListLabel), Columns: append(cols, ds.Column{Label: ds.M(i18n.EntrySource)}, ds.Column{Label: ds.M(i18n.EntryReversal)}),
		Empty: ds.Empty{Icon: "book-open", Title: ds.M(i18n.EntriesEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		cells := journalCells{ds.Code(r.Number), ds.Code(r.DocType), ds.Date(r.Posting), ds.OrDash(r.Header)}
		cells = cells.when(debits, journalAmount(r.Debits))
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, labelMsg(r.Source), reversalTag(r.Reversed, r.Reversal))})
	}
	return t
}

// reversalTag says an entry was reversed, or is a reversal; else the dash.
func reversalTag(reversed, reversal bool) templ.Component {
	switch {
	case reversed:
		return ds.Tag{Label: ds.M(i18n.EntryReversedTag)}
	case reversal:
		return ds.Tag{Label: ds.M(i18n.EntryReversalTag), Tone: ds.Info}
	}
	return ds.Dash
}
