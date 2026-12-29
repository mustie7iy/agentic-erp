package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SettleRunFormPage is the new settlement run's page on the document
// template: the company and the period asked for first, then what a run
// would settle and the form that starts it; for a person who may not
// start runs, a notice alone.
func SettleRunFormPage(s Shell, f SettleRunForm) templ.Component {
	return Screen(s, settleRunFormPage(f))
}

// settleRunFormPage fills the document. The page's one primary button
// is the preview's until there is a run to start, whose button is a
// danger: it posts.
func settleRunFormPage(f SettleRunForm) templ.Component {
	title := ds.M(i18n.SettleRunNew)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SettleNav), Href: SettlementRunsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.SettleRunNewLead)}
	if f.Barred {
		return barredPage(header, i18n.MrpBarredTitle, i18n.SettleRunBarred)
	}
	p := ds.DocumentPage{Header: header}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	body := []templ.Component{ds.Card{Body: settleAskForm(f)}}
	if f.Preview != nil {
		body = append(body, settlePreviewCards(*f.Preview)...)
	}
	p.Body = ds.Group(body...)
	return p
}

// settleAskForm asks for the company and the period: a GET form, which
// previews the run.
func settleAskForm(f SettleRunForm) ds.Form {
	company := msgError(ds.Field{Kind: ds.SelectField, ID: "settle-run-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
		Options: options(append([]Option{{Text: ""}}, f.Companies...))}, f.CompanyError)
	year := msgError(settleYearField("settle-run-year", f.Year, f.Picks, "#settle-run-company"), f.YearError)
	period := msgError(settlePeriodField("settle-run-period", f.Period, f.Picks), f.PeriodError)
	submit := ds.Button{Label: ds.M(i18n.SettleRunPreviewButton), Submit: true, Attrs: templ.Attributes{"id": "settle-run-preview"}}
	if f.Preview == nil {
		submit.Kind = ds.Primary
	}
	fields := []ds.Field{company, year, period}
	return ds.Form{ID: "settle-run-ask", Action: NewSettlementRunPath, Get: true, Errors: settleErrors("settle-run-errors", fields),
		Sections: []ds.Section{{Title: ds.M(i18n.SettleRunAsk), Help: ds.M(i18n.SettleRunAskHelp), Fields: fields}}, Actions: submit}
}

// settlePreviewCards are what the run would settle, its orders, and the
// form that starts it; when it would settle nothing, a notice in the
// form's place.
func settlePreviewCards(v SettlePreview) []templ.Component {
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.SettleRunPreviewTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(v.Company)}, {Label: ds.M(i18n.SettlePeriodCol), Value: settlePeriod(v.Year, v.Period)},
		{Label: ds.M(i18n.SettlePosted), Value: ds.Date(v.Posted)}, {Label: ds.M(i18n.SettleRunSelected), Value: ds.Count(v.Selected)},
		{Label: ds.M(i18n.SettleRunToSettle), Value: ds.Count(v.ToSettle)}, {Label: ds.M(i18n.SettleRunRefused), Value: ds.Count(v.Refused)},
		{Label: ds.M(i18n.SettleRunToAmount), Value: money(v.Amount)}}}},
		ds.Card{Title: ds.M(i18n.SettleRunOrdersTitle), Body: settlePreviewTable(v)}}
	if v.ToSettle == 0 {
		return append(cards, ds.Message{ID: "settle-run-nothing", Body: ds.M(i18n.SettleRunNothingToStart)})
	}
	s := v.Start
	return append(cards, ds.Card{Body: ds.ActionForm{ID: "settle-run-start", Action: NewSettlementRunPath, CSRF: s.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: s.Key}, {Name: FieldCompany, Value: s.Company}, {Name: FieldYear, Value: s.Year},
			{Name: FieldPeriod, Value: s.Period}},
		Title: ds.M(i18n.SettleRunStartTitle), Help: ds.M(i18n.SettleRunStartHint),
		Submit: ds.Button{Label: ds.M(i18n.SettleRunStartButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "settle-run-start-button"}}}})
}

// settlePreviewTable is a page of the orders the run would select, by
// code: what it would do with each.
func settlePreviewTable(v SettlePreview) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SettleRunOrdersTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.SettleOrderCol, i18n.SettleOrderName, i18n.SettleOutcomeCol, i18n.SettleReceiver, i18n.SettleAmount,
			i18n.SettleAccounts, i18n.SettleWhy}, i18n.SettleAmount, i18n.SettleAccounts),
		Empty:      ds.Empty{Icon: "arrow-circle-right", Title: ds.M(i18n.SettleRunPreviewEmpty)},
		Pagination: ds.Pagination{Next: v.More},
	}
	for _, o := range v.Orders {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(o.Code, o.Path), ds.Excerpt(o.Name), settleTag(o.Outcome), code(o.Receiver),
			optionalMoney(o.Amount), settleCount(o.Accounts), settleWhy(o.Refusal)}})
	}
	return t
}
