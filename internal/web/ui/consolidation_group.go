package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The group's chart of accounts (listGroupAccounts) and its consolidated
// asset history sheet (getConsolidatedAssetHistorySheet; ADR-0057 §9,
// ADR-0059 §7; lane scrclose, PO 2026-12-22), reached from the
// consolidation runs' list. Every figure is the API's: the pages sum and
// translate nothing.

// The pages' paths and filters.
const (
	GroupAccountsPath    = ConsolidationPath + "/accounts"
	ConsolAssetSheetPath = ConsolidationPath + "/asset-history"
	FieldAccountType     = "type"
	FieldAccountRole     = "role"
)

// GroupAccountsFor is the group chart filtered by q.
func GroupAccountsFor(q url.Values) string { return listPath(GroupAccountsPath, q) }

// GroupAccountRow is an account of the group chart.
type GroupAccountRow struct {
	Number, Name string
	Type         Label
	Role         Label // zero: no role a run computes
	Elimination  string
	Mapped       int32
}

// GroupAccountList is the group chart in number order, filtered by type
// and role.
type GroupAccountList struct {
	Type, Role string
	Rows       []GroupAccountRow
	More       string
	Refusal    *Refusal
	Invalid    bool
}

// groupAccountTypes and groupAccountRoles are the values the API names,
// in its order.
var (
	groupAccountTypes = []struct {
		value string
		label i18n.Key
	}{{"asset", i18n.GroupAccountTypeAsset}, {"liability", i18n.GroupAccountTypeLiability}, {"equity", i18n.GroupAccountTypeEquity},
		{"revenue", i18n.GroupAccountTypeRevenue}, {"expense", i18n.GroupAccountTypeExpense}}
	groupAccountRoles = []struct {
		value string
		label i18n.Key
	}{{"cta", i18n.ConsolRoleCTA}, {"retained_earnings", i18n.ConsolRoleRetained}, {"nci", i18n.ConsolRoleNCI}, {"goodwill", i18n.ConsolRoleGoodwill}}
)

// GroupAccounts is the group chart on the list template.
func GroupAccounts(s Shell, l GroupAccountList) templ.Component {
	return Screen(s, groupAccountsPage(l))
}

// groupAccountsPage fills the list.
func groupAccountsPage(l GroupAccountList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ConsolTitle), Href: ConsolidationPath}, {Label: ds.M(i18n.GroupAccountsTitle)}},
			Title: ds.M(i18n.GroupAccountsTitle), Sub: ds.M(i18n.GroupAccountsLead)},
		Filters: groupAccountFilters(l),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.GroupAccountsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = groupAccountsTable(l)
	}
	return p
}

// groupAccountFilters are the chart's type and role, a plain GET form; a
// value the address names that the workspace does not know is offered
// as it is.
func groupAccountFilters(l GroupAccountList) ds.FilterBar {
	choice := func(chosen string, values []struct {
		value string
		label i18n.Key
	}, every i18n.Key) []ds.Option {
		out := []ds.Option{{Value: "", Label: ds.M(every), Selected: chosen == ""}}
		known := chosen == ""
		for _, v := range values {
			known = known || v.value == chosen
			out = append(out, ds.Option{Value: v.value, Label: ds.M(v.label), Selected: v.value == chosen})
		}
		if !known {
			out = append(out, ds.Option{Value: chosen, Label: ds.Raw(chosen), Selected: true})
		}
		return out
	}
	return ds.FilterBar{Action: GroupAccountsPath, Clear: GroupAccountsPath, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "group-accounts-type", Name: FieldAccountType, Label: ds.M(i18n.GroupAccountType),
			Options: choice(l.Type, groupAccountTypes, i18n.GroupAccountEveryType)},
		{Kind: ds.SelectField, ID: "group-accounts-role", Name: FieldAccountRole, Label: ds.M(i18n.GroupAccountRole),
			Options: choice(l.Role, groupAccountRoles, i18n.GroupAccountEveryRole)}}}
}

// groupAccountsTable are the chart's accounts in number order.
func groupAccountsTable(l GroupAccountList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.GroupAccountsTitle),
		Columns: columns([]i18n.Key{i18n.GroupAccountNumber, i18n.GroupAccountName, i18n.GroupAccountType, i18n.GroupAccountRole,
			i18n.GroupAccountElimination, i18n.GroupAccountMapped}, i18n.GroupAccountMapped),
		Empty:      ds.Empty{Title: ds.M(i18n.GroupAccountsEmpty), Body: ds.M(i18n.GroupAccountsEmptyBody)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		role := templ.Component(none)
		if r.Role != (Label{}) {
			role = labelTag(r.Role, ds.Info)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Number), ds.Data(r.Name), labelMsg(r.Type), role, party(r.Elimination),
			ds.Count(r.Mapped)}})
	}
	return t
}

// ConsolSheetFilters are the consolidated sheet's group and fiscal year
// as chosen, with what is wrong with them.
type ConsolSheetFilters struct {
	Groups    []Option
	Year      string
	YearError i18n.Key
	Years     Lookup // the fiscal years of the group chosen, or of every group offered
}

// ConsolSheetValues are a row's, a company's or the totals' amounts:
// the cost's columns, then the accumulated depreciation's with the net
// book values, in the order of the tables' columns.
type ConsolSheetValues struct {
	Cost, Accumulated []Money
}

// ConsolSheetRow is an asset class of the sheet.
type ConsolSheetRow struct {
	Code, Name string
	Values     ConsolSheetValues
}

// ConsolSheetCompany is a company the sheet consolidates: its role, its
// currency and the rates its values were translated at, and its totals.
type ConsolSheetCompany struct {
	Company                  string
	Role                     Label
	Currency                 string
	OpeningRate, ClosingRate string // "" for a rate the company needed none of
	Closing, Accumulated     Money
	NetBookValue             Money
}

// ConsolSheet is the group's sheet of a fiscal year.
type ConsolSheet struct {
	Group              string
	Year               int32
	From, To           time.Time
	Currency, RateType string
	Rows               []ConsolSheetRow
	Totals             ConsolSheetValues
	Companies          []ConsolSheetCompany
}

// ConsolSheetPage is the consolidated sheet's page: its filters, and the
// sheet or the API's refusal of it.
type ConsolSheetPage struct {
	Filters ConsolSheetFilters
	Sheet   *ConsolSheet
	Refusal *Refusal
}

// The sheet's columns (IAS 16.73(e)): the cost's, then the accumulated
// depreciation's and the net book value's, each with the exchange
// differences on translation.
var (
	consolCostColumns = []i18n.Key{i18n.DeprRunOpening, i18n.DeprRunAcquisitions, i18n.DeprRunRetirements, i18n.DeprRunTransfers,
		i18n.ConsolSheetExchange, i18n.DeprRunClosing}
	consolAccumColumns = []i18n.Key{i18n.DeprRunOpening, i18n.DeprRunDepreciation, i18n.DeprRunImpairment, i18n.DeprRunImpairmentRev,
		i18n.DeprRunRetirements, i18n.DeprRunTransfers, i18n.ConsolSheetExchange, i18n.DeprRunClosing, i18n.DeprRunNbvOpening, i18n.DeprRunNbvClosing}
)

// ConsolAssetSheet is the consolidated asset history sheet on the
// document template: its filters, then, for a group and year, what it is
// of, its cost and accumulated depreciation by class with the API's
// totals, and the companies with their rates.
func ConsolAssetSheet(s Shell, v ConsolSheetPage) templ.Component {
	return Screen(s, consolSheetPage(v))
}

// consolSheetPage fills the document; until a group is chosen, or when
// the API refused the sheet, a notice stands in its place.
func consolSheetPage(v ConsolSheetPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ConsolTitle), Href: ConsolidationPath},
		{Label: ds.M(i18n.ConsolSheetTitle)}}, Title: ds.M(i18n.ConsolSheetTitle), Sub: ds.M(i18n.ConsolSheetLead)}}
	body := []templ.Component{consolSheetBar(v.Filters)}
	switch {
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Sheet == nil:
		p.Notice = ds.Message{ID: "consol-sheet-choose", Body: ds.M(i18n.ConsolSheetChoose)}
	default:
		sh := *v.Sheet
		p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ConsolGroup), Value: ds.Data(sh.Group)},
			{Label: ds.M(i18n.DeprRunPeriodStart), Value: ds.Date(sh.From)}, {Label: ds.M(i18n.DeprRunPeriodEnd), Value: ds.Date(sh.To)},
			{Label: ds.M(i18n.DeprRunCurrency), Value: ds.Code(sh.Currency)}, {Label: ds.M(i18n.ConsolSheetRateType), Value: ds.Code(sh.RateType)}}}
		body = append(body,
			ds.Card{Title: ds.M(i18n.DeprRunCostTitle), Body: consolSheetTable(sh, i18n.DeprRunCostTitle, consolCostColumns, true)},
			ds.Card{Title: ds.M(i18n.DeprRunAccumTitle), Body: consolSheetTable(sh, i18n.DeprRunAccumTitle, consolAccumColumns, false)},
			ds.Card{Title: ds.M(i18n.ConsolSheetCompanies), Body: consolSheetCompanies(sh.Companies)})
	}
	p.Body = ds.Group(body...)
	return p
}

// consolSheetBar is the sheet's group and year, a plain GET form.
func consolSheetBar(f ConsolSheetFilters) ds.FilterBar {
	return ds.FilterBar{Action: ConsolAssetSheetPath, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "consol-sheet-group", Name: FieldGroup, Label: ds.M(i18n.ConsolGroup),
			Options: options(append([]Option{{Text: ""}}, f.Groups...))},
		yearFilter(msgError(ds.Field{ID: "consol-sheet-year", Name: FieldYear, Label: ds.M(i18n.ConsolYear), Value: f.Year,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years, "", "#consol-sheet-group")}}
}

// consolSheetTable is one of the sheet's two tables: each class's
// amounts of the columns, cost or accumulated, and the API's totals in
// its foot.
func consolSheetTable(sh ConsolSheet, caption i18n.Key, amounts []i18n.Key, cost bool) ds.Table {
	pick := func(x ConsolSheetValues) []Money {
		if cost {
			return x.Cost
		}
		return x.Accumulated
	}
	t := ds.Table{
		Caption: ds.M(caption), Density: "compact", Zebra: true,
		Columns: columns(append([]i18n.Key{i18n.DeprRunClass, i18n.DeprRunDescription}, amounts...), amounts...),
		Empty:   ds.Empty{Icon: "document-bullet-list", Title: ds.M(i18n.DeprRunSheetEmpty)},
		Foot:    deprRunAmountCells([]templ.Component{ds.M(i18n.DeprRunTotal), none}, pick(sh.Totals)),
	}
	for _, r := range sh.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: deprRunAmountCells([]templ.Component{ds.Code(r.Code), party(r.Name)}, pick(r.Values))})
	}
	return t
}

// consolSheetCompanies are the companies the sheet consolidates, with
// the rates the API translated each at and its closing values.
func consolSheetCompanies(companies []ConsolSheetCompany) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ConsolSheetCompanies), Density: "compact",
		Columns: columns([]i18n.Key{i18n.InvoiceCompany, i18n.ConsolSheetRole, i18n.DeprRunCurrency, i18n.ConsolSheetOpeningRate,
			i18n.ConsolSheetClosingRate, i18n.DeprRunClosing, i18n.DeprRunAccumTitle, i18n.DeprRunNbvClosing},
			i18n.ConsolSheetOpeningRate, i18n.ConsolSheetClosingRate, i18n.DeprRunClosing, i18n.DeprRunAccumTitle, i18n.DeprRunNbvClosing)}
	for _, c := range companies {
		opening := templ.Component(none)
		if c.OpeningRate != "" {
			opening = ds.Number(c.OpeningRate)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(c.Company), labelMsg(c.Role), ds.Code(c.Currency), opening,
			ds.Number(c.ClosingRate), money(c.Closing), money(c.Accumulated), money(c.NetBookValue)}})
	}
	return t
}
