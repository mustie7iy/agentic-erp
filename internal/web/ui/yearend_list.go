package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// YearCloses is the year closes' list (ADR-0060 §8) on the list template
// (ADR-0085): the closes by status as tabs, filtered by company and
// fiscal year in a plain GET form, each linked to its page; above them
// the start of a year close for a person who may manage closes, and the
// way to the balance carry-forwards.
func YearCloses(s Shell, l YearCloseList) templ.Component {
	return Screen(s, yearClosesPage(l))
}

// yearClosesPage fills the list: the start's form and the refusals are
// its notices.
func yearClosesPage(l YearCloseList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.YearEndNav), Sub: ds.M(i18n.YearEndLead),
			Tabs: statusTabs(i18n.YearEndStatusNav, l.Tabs)},
		Filters: yearEndFilters(YearEndPath, YearClosesPath(statusOnly(l.Filters.Status)), "year-end", l.Filters),
	}
	if l.CarryForwards != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.YearEndCarryLink), Href: l.CarryForwards, Icon: "arrow-right"}
	}
	var notices []templ.Component
	if l.StartRefusal != nil {
		notices = append(notices, RefusalMessage(*l.StartRefusal))
	}
	if l.Start != nil {
		notices = append(notices, ds.Card{Body: yearEndStartForm(*l.Start, YearEndStartPath, "year-end-start", i18n.YearEndStartTitle, i18n.YearEndStartLead,
			i18n.YearEndStartSubmit)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.YearEndRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = yearClosesTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// yearEndFilters are a year-end list's filters, a plain GET form keeping
// the status, so a filtered list is an address to keep or share. The
// companies are not offered when they could not be listed.
func yearEndFilters(action, clear, id string, f YearEndFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: action, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}, Clear: clear}
	if f.Companies != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: id + "-filter-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append(all, options(f.Companies)...)})
	}
	bar.Fields = append(bar.Fields, filtered(msgError(ds.Field{ID: id + "-filter-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint),
		Value: f.Year, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years.Filter(f.Year, i18n.InvoicesStatusAll)))
	return bar
}

// yearEndStartForm is a year-end list's form: a company and a fiscal
// year, posted with the CSRF token and a fresh idempotency key. Its
// button is the list's primary action.
func yearEndStartForm(f YearEndStart, action, id string, title, lead, submit i18n.Key) ds.Form {
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: id + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany),
			Options: options(f.Companies), Required: true}, f.CompanyError),
		picked(msgError(ds.Field{ID: id + "-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint), Value: f.Year,
			Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years.Choose(f.Year, false, "#"+id+"-company")),
	}
	return ds.Form{Action: action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(title), Help: ds.M(lead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(submit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// yearClosesTable is a page of year closes, the latest year end first.
func yearClosesTable(l YearCloseList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.YearEndListLabel),
		Columns: columns([]i18n.Key{i18n.InvoiceCompany, i18n.PeriodYear, i18n.YearEndColYearEnd, i18n.YearEndColStatus, i18n.YearEndColTasks,
			i18n.YearEndColOverdue, i18n.YearEndColSignedOffBy, i18n.YearEndColSignedOffAt}, i18n.YearEndColOverdue),
		Empty:      ds.Empty{Icon: "archive", Title: ds.M(i18n.YearEndEmpty), Body: ds.M(i18n.YearEndEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			yearEndCompany(r.CompanyCode, r.Company), ds.Raw(yearText(r.Year)), ds.Date(r.YearEnd), labelTag(r.Status, yearEndTone(r.Status)),
			ds.M(i18n.YearEndTasksOf, r.Done, r.Total), ds.Count(r.Overdue), party(r.SignedOffBy), yearEndDay(r.SignedOffAt),
		}})
	}
	return t
}

// yearEndCompany is a company as the API names it: its code and its name,
// which is data.
func yearEndCompany(code, name string) templ.Component {
	return ds.Group(ds.Code(code), ds.Value(" "), ds.Data(name))
}

// yearEndDay is the day of an instant in UTC, as the period's page shows
// one (no screen states a time's zone yet), or the dash without one.
func yearEndDay(at *time.Time) templ.Component {
	if at == nil {
		return none
	}
	return ds.Date(at.UTC())
}

// yearEndTone is the tone of a year close's status; the word says it.
func yearEndTone(l Label) string {
	switch l.Key {
	case i18n.YearEndStatusSignedOff:
		return ds.Success
	case i18n.YearEndStatusOpen:
		return ds.Info
	default:
		return ds.Neutral
	}
}
