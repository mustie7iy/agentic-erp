package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// LeaseRuns is the lease runs' list on the list template: the runs of
// the companies the person may act in, the latest posting date first,
// filtered by company, each linked to its page; running a period is the
// page's primary action for a person who may.
func LeaseRuns(s Shell, l LeaseRunList) templ.Component {
	return Screen(s, leaseRunsPage(l))
}

// leaseRunsPage fills the list.
func leaseRunsPage(l LeaseRunList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.LeaseNavRuns), Sub: ds.M(i18n.LeaseRunsLead)},
		Filters: companyFilter(LeaseRunsPath, "lease-runs-company", l.Companies, nil)}
	if l.Company != "" {
		p.Filters.Clear = LeaseRunsPath
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.LeaseRunNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.LeaseRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = leaseRunsTable(l)
	}
	return p
}

// leaseRunsTable is a page of runs.
func leaseRunsTable(l LeaseRunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.LeaseNavRuns),
		Columns: columns([]i18n.Key{i18n.FilterCompany, i18n.LeasePeriod, i18n.LeasePostingDate, i18n.LeaseContracts, i18n.LeasePostings,
			i18n.LeaseInterest, i18n.LeaseDepreciation, i18n.LeaseRunBy, i18n.LeaseRunAt}, i18n.LeaseContracts, i18n.LeasePostings, i18n.LeaseInterest,
			i18n.LeaseDepreciation),
		Empty:      ds.Empty{Icon: "calendar-month", Title: ds.M(i18n.LeaseRunsEmpty), Body: ds.M(i18n.LeaseRunsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Company), leasePeriod(r.Year, r.Period), ds.Date(r.Posted),
			ds.Count(r.Contracts), ds.Count(r.Postings), money(r.Interest), money(r.Depreciation), principal(r.By), ds.DateTime(r.At)}})
	}
	return t
}

// leasePeriod is a fiscal year and period, as the ledger's pages write
// them.
func leasePeriod(year, period int32) ds.Msg { return ds.M(i18n.PeriodHeading, period, yearText(year)) }

// LeaseRunFormPage is the form that runs a company's period on the
// document template: the company, year and period, and what the run
// posts said before its button, the danger kind; for a person who may
// not run, a notice alone.
func LeaseRunFormPage(s Shell, f LeaseRunForm) templ.Component {
	return Screen(s, leaseRunFormPage(f))
}

// leaseRunFormPage fills the document.
func leaseRunFormPage(f LeaseRunForm) templ.Component {
	title := ds.M(i18n.LeaseRunNew)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNavRuns), Href: LeaseRunsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.LeaseRunNewLead)}
	if f.Barred {
		return barredPage(header, i18n.LeaseBarredTitle, i18n.LeaseRunBarred)
	}
	company := msgError(ds.Field{Kind: ds.SelectField, ID: "lease-run-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.LeaseCompanyChoose)}}, options(f.Companies)...)}, f.CompanyError)
	year := msgError(ds.Field{ID: "lease-run-year", Name: FieldYear, Label: ds.M(i18n.LeaseYear), Value: f.Year, Required: true,
		Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError)
	period := msgError(ds.Field{ID: "lease-run-period", Name: FieldPeriod, Label: ds.M(i18n.LeasePeriod), Help: ds.M(i18n.LeasePeriodHint), Value: f.Period,
		Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.PeriodError)
	p := ds.DocumentPage{Header: header}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	year, period = yearChosen(year, f.Picks.Years, "#lease-run-company"), periodChosen(period, f.Picks.Periods)
	p.Body = ds.Card{Body: ds.ActionForm{ID: "lease-run-form", Action: NewLeaseRunPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Title: ds.M(i18n.LeaseRunPostsTitle), Help: ds.M(i18n.LeaseRunPostsHint), Fields: []ds.Field{company, year, period},
		Submit: ds.Button{Label: ds.M(i18n.LeaseRunButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "lease-run-button"}}}}
	return p
}

// LeaseRun is a lease run on the document template: what it posted, and
// a page of its postings, each linked to its contract and its entry.
func LeaseRun(s Shell, d LeaseRunPage) templ.Component {
	return Screen(s, leaseRunDocument(d))
}

// leaseRunDocument fills the document.
func leaseRunDocument(d LeaseRunPage) ds.DocumentPage {
	t := ds.Table{Caption: ds.M(i18n.LeasePostingsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LeaseNumber, i18n.LeaseLessor, i18n.LeaseCenter, i18n.LeaseLines, i18n.LeaseInterest, i18n.LeaseDepreciation,
			i18n.LeaseEntry}, i18n.LeaseInterest, i18n.LeaseDepreciation),
		Empty:      ds.Empty{Icon: "document-table", Title: ds.M(i18n.LeasePostingsNone)},
		Pagination: ds.Pagination{Prev: d.Prev, Next: d.More}}
	for _, l := range d.Lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(l.Number, l.Path), partyCell(l.Lessor), code(l.Center),
			ds.M(i18n.LeaseLinesOf, l.First, l.Last), money(l.Interest), money(l.Depreciation), codeLink(l.Entry.Number, l.Entry.Path)}})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNavRuns), Href: LeaseRunsPath}, {Label: leasePeriod(d.Year, d.Period)}},
			Title: ds.M(i18n.LeaseRunTitle), Sub: ds.Raw(d.Company)},
		Notice: journalNotice("lease-run-done", d.Done, nil),
		Body: ds.Group(ds.Card{Title: ds.M(i18n.LeaseRunPostedTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.LeasePeriod), Value: leasePeriod(d.Year, d.Period)}, {Label: ds.M(i18n.LeasePostingDate), Value: ds.Date(d.Posted)},
			{Label: ds.M(i18n.LeaseContracts), Value: ds.Count(d.Contracts)}, {Label: ds.M(i18n.LeasePostings), Value: ds.Count(d.Postings)},
			{Label: ds.M(i18n.LeaseInterest), Value: money(d.Interest)}, {Label: ds.M(i18n.LeaseDepreciation), Value: money(d.Depreciation)},
			{Label: ds.M(i18n.LeaseRunPaymentCount), Value: ds.Count(d.Payments.Count)}, {Label: ds.M(i18n.LeaseRunPaymentAmount), Value: money(d.Payments.Amount)},
			{Label: ds.M(i18n.LeaseRunBy), Value: principal(d.By)}, {Label: ds.M(i18n.LeaseRunAt), Value: ds.DateTime(d.At)}}}},
			ds.Card{Title: ds.M(i18n.LeasePostingsTitle), Body: t}, ds.Card{Title: ds.M(i18n.LeaseRunPaymentsTitle), Body: leaseRunPaymentsTable(d.Payments)}),
	}
}
