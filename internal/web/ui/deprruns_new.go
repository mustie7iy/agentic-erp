package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// deprRunMethods are the depreciation methods the catalog names.
var deprRunMethods = map[string]i18n.Key{"straight_line": i18n.DeprRunMethodStraight, "declining_balance": i18n.DeprRunMethodDeclining}

// DeprRunMethod is a depreciation method in its words, as Label holds an
// open enumeration's value.
func DeprRunMethod(v string) Label { return Label{Key: deprRunMethods[v], Raw: v} }

// DeprRunFormPage is the new depreciation run's page on the document
// template: the company, ledger and period asked for first, then what
// the run would post and the form that starts it; for a person who may
// not start runs, a notice alone.
func DeprRunFormPage(s Shell, f DeprRunForm) templ.Component {
	return Screen(s, deprRunFormPage(f))
}

// deprRunFormPage fills the document. The page's one primary button is
// the preview's until there is a run to start, whose button is a danger:
// it posts.
func deprRunFormPage(f DeprRunForm) templ.Component {
	title := ds.M(i18n.DeprRunNew)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.DeprRunNav), Href: DepreciationRunsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.DeprRunNewLead)}
	if f.Barred {
		return barredPage(header, i18n.MrpBarredTitle, i18n.DeprRunBarred)
	}
	cards := []templ.Component{ds.Card{Body: deprRunAskForm(f)}}
	if f.Preview != nil {
		cards = append(cards, deprRunPreviewCards(*f.Preview)...)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Group(cards...)}
}

// deprRunAskForm asks for the company, the ledger and the period, the
// fiscal year and the period chosen from the company's: a GET form,
// which previews the run.
func deprRunAskForm(f DeprRunForm) ds.Form {
	company := msgError(ds.Field{Kind: ds.SelectField, ID: "deprrun-new-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
		Options: options(append([]Option{{Text: ""}}, f.Companies...))}, f.CompanyError)
	fields := []ds.Field{company}
	if f.Ledgers != nil {
		ledger := msgError(deprRunLedgerChoice("deprrun-new-ledger", f.Ledger, i18n.DeprRunLedgerLeading, f.Ledgers), f.LedgerError)
		ledger.Help = ds.M(i18n.DeprRunLedgerHint)
		fields = append(fields, ledger)
	}
	year := deprRunYearField("deprrun-new-year", f.Year, f.YearError)
	year.Required = true
	period := msgError(ds.Field{ID: "deprrun-new-period", Name: FieldPeriod, Label: ds.M(i18n.DeprRunPeriod), Help: ds.M(i18n.DeprRunPeriodHint),
		Value: f.Period, Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.PeriodError)
	fields = append(fields, yearChosen(year, f.Picks.Years, "#deprrun-new-company"), periodChosen(period, f.Picks.Periods))
	submit := ds.Button{Label: ds.M(i18n.DeprRunPreviewButton), Submit: true, Attrs: templ.Attributes{"id": "deprrun-preview"}}
	if f.Preview == nil {
		submit.Kind = ds.Primary
	}
	return ds.Form{ID: "deprrun-ask", Action: NewDepreciationRunPath, Get: true, Errors: settleErrors("deprrun-errors", fields),
		Sections: []ds.Section{{Title: ds.M(i18n.DeprRunAsk), Help: ds.M(i18n.DeprRunAskHelp), Fields: fields}}, Actions: submit}
}

// deprRunPreviewCards are what the run would post as the API totalled
// it, the lines it would post, a page of its assets, and the form that
// starts it.
func deprRunPreviewCards(v DeprRunPreview) []templ.Component {
	s := v.Start
	return []templ.Component{
		ds.Card{Title: ds.M(i18n.DeprRunPreviewTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(v.Company)}, {Label: ds.M(i18n.DeprRunLedger), Value: code(v.Ledger)},
			{Label: ds.M(i18n.DeprRunPeriodCol), Value: settlePeriod(v.Year, v.Period)},
			{Label: ds.M(i18n.DeprRunPeriodStart), Value: ds.Date(v.From)}, {Label: ds.M(i18n.DeprRunPeriodEnd), Value: ds.Date(v.To)},
			{Label: ds.M(i18n.DeprRunAssets), Value: ds.Count(v.Assets)}, {Label: ds.M(i18n.DeprRunPlanned), Value: money(v.Planned)},
			{Label: ds.M(i18n.DeprRunBooked), Value: money(v.Booked)}, {Label: ds.M(i18n.DeprRunDifference), Value: money(v.Difference)}}}},
		ds.Card{Title: ds.M(i18n.DeprRunLinesTitle), Body: deprRunLinesTable(v.Lines)},
		ds.Card{Title: ds.M(i18n.DeprRunItemsTitle), Body: deprRunItemsTable(v)},
		ds.Card{Body: ds.ActionForm{ID: "deprrun-start", Action: NewDepreciationRunPath, CSRF: s.CSRF,
			Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: s.Key}, {Name: FieldCompany, Value: s.Company}, {Name: FieldLedger, Value: s.Ledger},
				{Name: FieldYear, Value: s.Year}, {Name: FieldPeriod, Value: s.Period}},
			Title: ds.M(i18n.DeprRunStartTitle), Help: ds.M(i18n.DeprRunStartHint),
			Submit: ds.Button{Label: ds.M(i18n.DeprRunStartButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "deprrun-start-button"}}}},
	}
}

// deprRunLinesTable are the lines the run would post, per account and
// centers: the expense debit positive, the accumulated depreciation
// credit negative, as the API wrote them.
func deprRunLinesTable(lines []DeprRunLine) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DeprRunLinesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.DeprRunAccount, i18n.DeprRunCostCenter, i18n.DeprRunProfitCenter, i18n.DeprRunLineAmount}, i18n.DeprRunLineAmount),
		Empty:   ds.Empty{Icon: "arrow-trending-down", Title: ds.M(i18n.DeprRunLinesEmpty)},
	}
	for _, l := range lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Excerpt(l.Account), codeOrNone(l.CostCenter), codeOrNone(l.ProfitCenter), money(l.Amount)}})
	}
	return t
}

// deprRunItemsTable is a page of the assets the run would select, by
// number: what is planned, booked and to post for each.
func deprRunItemsTable(v DeprRunPreview) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DeprRunItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.DeprRunAsset, i18n.DeprRunDescription, i18n.DeprRunClass, i18n.DeprRunMethod, i18n.DeprRunCostCenter,
			i18n.DeprRunPlanned, i18n.DeprRunBooked, i18n.DeprRunDifference}, i18n.DeprRunPlanned, i18n.DeprRunBooked, i18n.DeprRunDifference),
		Empty:      ds.Empty{Icon: "arrow-trending-down", Title: ds.M(i18n.DeprRunItemsEmpty)},
		Pagination: ds.Pagination{Next: v.More},
	}
	for _, it := range v.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(it.Number, it.Path), ds.Excerpt(it.Description), code(it.Class),
			labelTag(it.Method, ds.Neutral), codeOrNone(it.CostCenter), money(it.Planned), money(it.Booked), money(it.Difference)}})
	}
	return t
}
