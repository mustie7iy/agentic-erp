package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// RevRecRuns is the revenue recognition runs' list on the list template
// (ADR-0068 §9): a company's or every run, the latest posting date first,
// each linked to its page, with the way to a new one.
func RevRecRuns(s Shell, l RevRecRunList) templ.Component {
	return Screen(s, revRecRunsPage(l))
}

// revRecRunsPage fills the list: a filter in the address that is no
// company, or the API's refusal, is said in the table's place.
func revRecRunsPage(l RevRecRunList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.RevRecNavRuns), Sub: ds.M(i18n.RevRecRunsLead)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RevRecRunNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: companyFilter(RevenueRunsPath, "revrec-runs-company", l.Companies, nil)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RevRecRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = revRecRunsTable(l)
	}
	return p
}

// revRecRunsTable is a page of runs, amounts as the API wrote them.
func revRecRunsTable(l RevRecRunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevRecNavRuns),
		Columns: columns([]i18n.Key{i18n.RevRecPeriodCol, i18n.InvoiceCompany, i18n.RevRecPosted, i18n.RevRecContracts, i18n.RevRecEntries,
			i18n.RevRecRevenue, i18n.RevRecAssets, i18n.RevRecLiabilities, i18n.RevRecRunBy, i18n.RevRecRunStatus}, i18n.RevRecContracts, i18n.RevRecEntries,
			i18n.RevRecRevenue, i18n.RevRecAssets, i18n.RevRecLiabilities),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.RevRecRunsEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{settlePeriod(r.Year, r.Period), ds.Code(r.Company), ds.Date(r.Posted),
			ds.Count(r.Contracts), ds.Count(r.Entries), money(r.Revenue), money(r.Assets), money(r.Liabilities), principal(r.By), revRecRunState(r.Reversed)}})
	}
	return t
}

// revRecRunState says whether a run is in force or was reversed (V047).
func revRecRunState(reversed bool) ds.Tag {
	if reversed {
		return ds.Tag{Label: ds.M(i18n.RevRecRunReversed)}
	}
	return ds.Tag{Label: ds.M(i18n.RevRecRunInForce), Tone: ds.Success}
}

// RevRecRun is a recognition run on the document template: its totals
// and the contracts it posted for, each with its journal entry.
func RevRecRun(s Shell, d RevRecRunDoc) templ.Component {
	return Screen(s, revRecRunDocument(d))
}

// revRecRunDocument fills the document.
func revRecRunDocument(d RevRecRunDoc) ds.DocumentPage {
	title := ds.M(i18n.RevRecRunTitle)
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RevRecNavRuns), Href: RevenueRunsPath}, {Label: title}},
		Title:      title, Sub: settlePeriod(d.Year, d.Period),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(d.Company)}, {Label: ds.M(i18n.RevRecPosted), Value: ds.Date(d.Posted)},
			{Label: ds.M(i18n.RevRecRunAt), Value: ds.DateTime(d.At)}, {Label: ds.M(i18n.RevRecRunBy), Value: principal(d.By)},
			{Label: ds.M(i18n.RevRecRunStatus), Value: revRecRunState(d.Reversal != nil)}}},
	}
	if r := d.Reversal; r != nil {
		header.Facts.Items = append(header.Facts.Items, ds.Fact{Label: ds.M(i18n.RevRecRunReversedAt), Value: ds.DateTime(r.At)},
			ds.Fact{Label: ds.M(i18n.RevRecRunReversedBy), Value: principal(r.By)}, ds.Fact{Label: ds.M(i18n.RevRecRunReversalReason), Value: ds.Excerpt(r.Reason)})
	}
	var notice templ.Component
	if d.Done != "" {
		notice = ds.Message{Tone: ds.Success, ID: "revrec-run-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)}
	}
	totals := ds.Card{Title: ds.M(i18n.RevRecRunTotals), Body: ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.RevRecContracts), Value: ds.Count(d.Contracts)}, {Label: ds.M(i18n.RevRecEntries), Value: ds.Count(d.Entries)},
		{Label: ds.M(i18n.RevRecRecognized), Value: money(d.Recognized)}, {Label: ds.M(i18n.RevRecBilled), Value: money(d.Billed)},
		{Label: ds.M(i18n.RevRecAssets), Value: money(d.Assets)}, {Label: ds.M(i18n.RevRecLiabilities), Value: money(d.Liabilities)},
		{Label: ds.M(i18n.RevRecRevenue), Value: money(d.Revenue)}}}}
	if d.Refusal != nil {
		notice = RefusalMessage(*d.Refusal)
	}
	var body []templ.Component
	if f := d.Reverse; f != nil {
		reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "revrec-run-reverse-reason", Name: FieldRevRecReason, Label: ds.M(i18n.RevRecRunReverseReason),
			Value: f.Reason, Required: true}, f.ReasonErr)
		form := dangerFieldForm("revrec-run-reverse", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.RevRecRunReverseHelp, i18n.RevRecRunReverse, reason)
		form.Title = ds.M(i18n.RevRecRunReverseTitle)
		body = append(body, ds.Decisions{Label: ds.M(i18n.RevRecRunActions), Forms: []ds.ActionForm{form}})
	}
	body = append(body, totals, ds.Card{Title: ds.M(i18n.RevRecPostingsTitle), Body: revRecPostingsTable(d)})
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Group(body...)}
}

// FieldRevRecReason is the reason a run is reversed for.
const FieldRevRecReason = "reason"

// RevenueRunReversePath is the address that reverses a run.
func RevenueRunReversePath(id string) string { return RevenueRunPath(id) + "/" + RevRecRunReverseVerb }

// RevRecRunReverseVerb ends the address that reverses a run.
const RevRecRunReverseVerb = "reverse"

// revRecPostingsTable is a page of the contracts the run posted for, by
// sales order number.
func revRecPostingsTable(d RevRecRunDoc) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevRecPostingsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RevRecOrderCol, i18n.RevRecCustomer, i18n.RevRecRecognized, i18n.RevRecBilled, i18n.RevRecAssets,
			i18n.RevRecLiabilities, i18n.RevRecRevenue, i18n.RevRecEntry}, i18n.RevRecRecognized, i18n.RevRecBilled, i18n.RevRecAssets, i18n.RevRecLiabilities,
			i18n.RevRecRevenue),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.RevRecPostingsEmpty)},
		Pagination: ds.Pagination{Next: d.More},
	}
	if d.Reversal != nil {
		t.Columns = append(t.Columns, ds.Column{Label: ds.M(i18n.RevRecReversalEntry)})
	}
	for _, p := range d.Postings {
		cells := []templ.Component{codeLink(p.Order, p.Contract), partyCell(p.Customer), money(p.Recognized), money(p.Billed),
			money(p.Assets), money(p.Liabilities), money(p.Revenue), codeLink(p.Entry, p.EntryPath)}
		if d.Reversal != nil {
			cells = append(cells, codeLink(p.Reversal, p.ReversalPath))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// RevRecRunFormPage is the form that runs revenue recognition for a
// company and a period on the form template; for a person who may not
// run it, a notice alone.
func RevRecRunFormPage(s Shell, f RevRecRunForm) templ.Component {
	return Screen(s, revRecRunFormPage(f))
}

// revRecRunFormPage fills the form: the company, the fiscal year and the
// period, both chosen from the company's, what the run posts, and its
// one danger button.
func revRecRunFormPage(f RevRecRunForm) templ.Component {
	title := ds.M(i18n.RevRecRunNew)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RevRecNavRuns), Href: RevenueRunsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.RevRecRunNewLead)}
	if f.Barred {
		return barredPage(header, i18n.RevRecBarredTitle, i18n.RevRecRunBarred)
	}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "revrec-run-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: options(append([]Option{{Text: ""}}, f.Companies...))}, f.CompanyError),
		yearChosen(msgError(ds.Field{ID: "revrec-run-year", Name: FieldYear, Label: ds.M(i18n.RevRecYear), Help: ds.M(i18n.RevRecYearHint), Value: f.Year,
			Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Picks.Years, "#revrec-run-company"),
		periodChosen(msgError(ds.Field{ID: "revrec-run-period", Name: FieldPeriod, Label: ds.M(i18n.RevRecPeriod), Help: ds.M(i18n.RevRecPeriodHint),
			Value: f.Period, Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.PeriodError), f.Picks.Periods),
	}
	form := ds.Form{ID: "revrec-run-form", Action: NewRevenueRunPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Errors:   settleErrors("revrec-run-errors", fields),
		Sections: []ds.Section{{Title: ds.M(i18n.RevRecRunAsk), Help: ds.M(i18n.RevRecRunHint), Fields: fields}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.RevRecRunSubmit), Kind: ds.DangerKind, Submit: true, Attrs: templ.Attributes{"id": "revrec-run-submit"}},
			ds.Button{Label: ds.M(i18n.RevRecRunsBack), Href: RevenueRunsPath})}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}
