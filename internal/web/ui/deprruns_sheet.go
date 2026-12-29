package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The asset history sheet's columns (ADR-0057 §9; IAS 16.73(d), (e)): the
// acquisition cost's, then the accumulated depreciation's and the net
// book value's, in the order of DeprRunValues.
var (
	deprRunCostColumns = []i18n.Key{i18n.DeprRunOpening, i18n.DeprRunAcquisitions, i18n.DeprRunRetirements, i18n.DeprRunTransfers,
		i18n.DeprRunClosing}
	deprRunAccumColumns = []i18n.Key{i18n.DeprRunOpening, i18n.DeprRunDepreciation, i18n.DeprRunImpairment, i18n.DeprRunImpairmentRev,
		i18n.DeprRunRetirements, i18n.DeprRunTransfers, i18n.DeprRunClosing, i18n.DeprRunNbvOpening, i18n.DeprRunNbvClosing}
	deprRunExpenseColumns = []i18n.Key{i18n.DeprRunTax, i18n.DeprRunPriceDiff, i18n.DeprRunExpensed, i18n.DeprRunGrIr}
)

// deprRunGroups are what a row of the sheet can be.
var deprRunGroups = []struct {
	value string
	label i18n.Key
}{{"class", i18n.DeprRunByClass}, {"asset", i18n.DeprRunByAsset}}

// deprRunCompanyField is a report's company, which it needs.
func deprRunCompanyField(id, value string, companies []Option, err i18n.Key) ds.Field {
	return msgError(ds.Field{Kind: ds.SelectField, ID: id, Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Value: value,
		Options: options(append([]Option{{Text: ""}}, companies...))}, err)
}

// deprRunSheetBar is the sheet's filters: a plain GET form.
func deprRunSheetBar(f DeprRunSheetFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: AssetHistorySheetPath, Fields: []ds.Field{deprRunCompanyField("deprrun-sheet-company", f.Company, f.Companies, f.CompanyError)}}
	if f.Ledgers != nil {
		bar.Fields = append(bar.Fields, deprRunLedgerChoice("deprrun-sheet-ledger", f.Ledger, i18n.DeprRunLedgerLeading, f.Ledgers))
	}
	groups := make([]ds.Option, 0, len(deprRunGroups))
	for _, g := range deprRunGroups {
		groups = append(groups, ds.Option{Value: g.value, Label: ds.M(g.label), Selected: g.value == f.GroupBy})
	}
	bar.Fields = append(bar.Fields, yearFilter(deprRunYearField("deprrun-sheet-year", f.Year, f.YearError), f.Years, "", "#deprrun-sheet-company"),
		ds.Field{Kind: ds.SelectField, ID: "deprrun-sheet-group", Name: FieldDeprRunGroup, Label: ds.M(i18n.DeprRunSheetGroup), Options: groups},
		listFilter(ds.Field{ID: "deprrun-sheet-class", Name: FieldDeprRunClass, Label: ds.M(i18n.DeprRunClass), Help: ds.M(i18n.DeprRunClassHint), Value: f.Class,
			Code: true}, f.Classes, i18n.InvoicesStatusAll))
	return bar
}

// DeprRunSheetPage is the asset history sheet (ADR-0057 §9) on the
// document template: its filters, then, for a company and year, what it
// is of, the acquisition cost's columns and the accumulated
// depreciation's with the net book values, each table totalled by the
// API.
func DeprRunSheetPage(s Shell, v DeprRunSheet) templ.Component {
	return Screen(s, deprRunSheetPage(v))
}

// deprRunSheetPage fills the document. Until a company is chosen, or
// when the API refused the sheet, a notice stands in its place.
func deprRunSheetPage(v DeprRunSheet) ds.DocumentPage {
	header := ds.PageHeader{Title: ds.M(i18n.DeprRunNavSheet), Sub: ds.M(i18n.DeprRunSheetLead)}
	var actions []templ.Component
	if v.CSV != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.DeprRunDownload), Icon: "arrow-download", Href: v.CSV})
	}
	// The order expenses are a report of their own, with their own
	// company and year: offered whether or not a sheet is shown, so a
	// person reaches them before choosing a company too (the crawl's
	// orphan).
	if v.Expenses != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.DeprRunExpensesTitle), Href: v.Expenses})
	}
	header.Actions = ds.Group(actions...)
	body := []templ.Component{deprRunSheetBar(v.Filters)}
	p := ds.DocumentPage{Header: header}
	switch {
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Head == nil:
		p.Notice = ds.Message{ID: "deprrun-sheet-choose", Body: ds.M(i18n.DeprRunSheetChoose)}
	default:
		first := i18n.DeprRunClass
		if v.ByAsset {
			first = i18n.DeprRunAsset
		}
		body = append(body, deprRunHeadFacts(*v.Head, true),
			ds.Card{Title: ds.M(i18n.DeprRunCostTitle), Body: deprRunSheetTable(v, first, i18n.DeprRunCostTitle, deprRunCostColumns, true)},
			ds.Card{Title: ds.M(i18n.DeprRunAccumTitle), Body: deprRunSheetTable(v, first, i18n.DeprRunAccumTitle, deprRunAccumColumns, false)})
	}
	p.Body = ds.Group(body...)
	return p
}

// deprRunHeadFacts are what a report read is of: the company, the
// sheet's ledger, the fiscal year's dates and the currency.
func deprRunHeadFacts(h DeprRunSheetHead, ledger bool) ds.Facts {
	items := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Excerpt(h.Company)}}
	if ledger {
		items = append(items, ds.Fact{Label: ds.M(i18n.DeprRunLedger), Value: code(h.Ledger)})
	}
	return ds.Facts{Items: append(items, ds.Fact{Label: ds.M(i18n.DeprRunPeriodStart), Value: ds.Date(h.From)},
		ds.Fact{Label: ds.M(i18n.DeprRunPeriodEnd), Value: ds.Date(h.To)}, ds.Fact{Label: ds.M(i18n.DeprRunCurrency), Value: ds.Code(h.Currency)})}
}

// deprRunSheetTable is one of the sheet's two tables: each row's
// amounts of the columns, cost or accumulated, and the API's totals in
// its foot.
func deprRunSheetTable(v DeprRunSheet, first, caption i18n.Key, amounts []i18n.Key, cost bool) ds.Table {
	pick := func(x DeprRunValues) []Money {
		if cost {
			return x.Cost
		}
		return x.Accumulated
	}
	t := ds.Table{
		Caption: ds.M(caption), Density: "compact", Zebra: true,
		Columns:    columns(append([]i18n.Key{first, i18n.DeprRunDescription}, amounts...), amounts...),
		Empty:      ds.Empty{Icon: "document-bullet-list", Title: ds.M(i18n.DeprRunSheetEmpty)},
		Pagination: ds.Pagination{Next: v.More},
		Foot:       deprRunAmountCells([]templ.Component{ds.M(i18n.DeprRunTotal), none}, pick(v.Totals)),
	}
	for _, r := range v.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: deprRunAmountCells([]templ.Component{codeLink(r.Code, r.Path), ds.Excerpt(r.Name)}, pick(r.Values))})
	}
	return t
}

// deprRunAmountCells are a row's first cells, then its amounts as the
// API wrote them.
func deprRunAmountCells(first []templ.Component, amounts []Money) []templ.Component {
	for _, a := range amounts {
		first = append(first, money(a))
	}
	return first
}

// DeprRunExpensesPage is the report of what invoices expensed on asset
// purchase order items (ADR-0057 §6) on the document template: the
// company and year, then the items with the API's amounts and totals and
// what no item can be given.
func DeprRunExpensesPage(s Shell, v DeprRunExpenses) templ.Component {
	return Screen(s, deprRunExpensesPage(v))
}

// deprRunExpensesPage fills the document.
func deprRunExpensesPage(v DeprRunExpenses) ds.DocumentPage {
	title := ds.M(i18n.DeprRunExpensesTitle)
	f := v.Filters
	bar := ds.FilterBar{Action: AssetOrderExpensesPath, Fields: []ds.Field{deprRunCompanyField("deprrun-exp-company", f.Company, f.Companies, f.CompanyError),
		yearFilter(deprRunYearField("deprrun-exp-year", f.Year, f.YearError), f.Years, "", "#deprrun-exp-company")}}
	p := ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.DeprRunNavSheet), Href: v.Sheet}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.DeprRunExpensesLead)}}
	body := []templ.Component{bar}
	switch {
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Head == nil:
		p.Notice = ds.Message{ID: "deprrun-exp-choose", Body: ds.M(i18n.DeprRunSheetChoose)}
	default:
		u := v.Unattributed
		body = append(body, deprRunHeadFacts(*v.Head, false), ds.Card{Title: title, Body: deprRunExpensesTable(v)},
			ds.Card{Title: ds.M(i18n.DeprRunUnattributedTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.DeprRunUnattributedHelp), Muted: true},
				ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.DeprRunExpensed), Value: money(u.Expensed)},
					{Label: ds.M(i18n.DeprRunDebits), Value: money(u.Debits)}, {Label: ds.M(i18n.DeprRunNegativeLines), Value: money(u.Credits)},
					{Label: ds.M(i18n.DeprRunEntries), Value: ds.Count(u.Entries)}}})})
	}
	p.Body = ds.Group(body...)
	return p
}

// deprRunExpensesTable is a page of the asset order items, by order and
// item, with the API's totals of every row in its foot.
func deprRunExpensesTable(v DeprRunExpenses) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DeprRunExpensesTitle), Density: "compact",
		Columns: columns(append([]i18n.Key{i18n.DeprRunOrder, i18n.DeprRunItem, i18n.DeprRunDescription, i18n.DeprRunAccount}, deprRunExpenseColumns...),
			append([]i18n.Key{i18n.DeprRunItem}, deprRunExpenseColumns...)...),
		Empty:      ds.Empty{Icon: "document-bullet-list", Title: ds.M(i18n.DeprRunExpensesEmpty)},
		Pagination: ds.Pagination{Next: v.More},
		Foot:       deprRunAmountCells([]templ.Component{ds.M(i18n.DeprRunTotal), none, none, none}, v.Totals),
	}
	for _, r := range v.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: deprRunAmountCells([]templ.Component{codeLink(r.Order, r.OrderPath), ds.Count(r.Item), ds.Excerpt(r.Description),
			ds.Excerpt(r.Account)}, r.Amounts)})
	}
	return t
}
