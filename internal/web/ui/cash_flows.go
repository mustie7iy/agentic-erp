package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forecast's flows (ADR-0051 §9; batch 117, lane cash): the flows of
// one currency behind a period or a liquidity item of the forecast, a
// page at a time, with the API's total of the shares it counts.

// ForecastFlowFilters are the drill-down's parameters as the person chose them.
type ForecastFlowFilters struct {
	CashLists
	Companies                         []Option
	Currency, From, To, Item          string
	Unclassified                      bool
	Certainty                         string // "": every flow
	Blocked                           bool
	CurrencyError, FromError, ToError i18n.Key
}

// ForecastFlowsPage is the flows' page: the filters, and the flows or why there
// are none; Forecast is the way back to the forecast they are behind.
type ForecastFlowsPage struct {
	Forecast string
	Filters  ForecastFlowFilters
	CashState
	Flows *ForecastFlowList
}

// ForecastFlowList is a page of flows, with the API's total and count of every
// page's.
type ForecastFlowList struct {
	ReadDate time.Time
	TimeZone string
	Total    Money
	Count    int32
	Rows     []ForecastFlowRow
	More     string // the next page's address
}

// ForecastFlowRow is one flow: its day, where it comes from and how certain it
// is, whose it is, its documents, its amount and the share of it the
// selection takes.
type ForecastFlowRow struct {
	Date              time.Time
	Source, Certainty Label
	Late, Counted     bool
	Partner           string // the supplier's or customer's number and name; "" to a person who may not read them
	Documents         []ForecastFlowDocument
	Further           int32 // the documents the API counted beyond those it listed
	Amount, Share     Money
}

// ForecastFlowDocument is a document a flow pays: what it is and its number.
type ForecastFlowDocument struct {
	Kind   Label
	Number string
}

// CashFlows are the flows behind a forecast's period or liquidity item.
func CashFlows(s Shell, fp ForecastFlowsPage) templ.Component { return Screen(s, cashFlowsPage(fp)) }

// cashFlowFilters are the drill-down's parameters as a GET form.
func cashFlowFilters(f ForecastFlowFilters) ds.FilterBar {
	currency := reportField("flows-currency", FieldCurrency, i18n.CashCurrency, i18n.CashCurrencyHint, f.Currency, f.CurrencyError)
	currency = barCurrency(currency, f.Currencies, f.Currency, "")
	currency.Required = true
	item := reportField("flows-item", FieldItem, i18n.CashItem, "", f.Item, "")
	item.Code, item.Pick = true, inBar(cashChoice(f.Items, f.Item, i18n.CashEveryItem))
	return ds.FilterBar{Action: CashFlowsPath, Fields: append(cashCompany("flows-company", f.Companies), currency,
		reportDate("flows-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError),
		reportDate("flows-to", FieldTo, i18n.CashFilterTo, "", f.To, f.ToError), item,
		ds.Field{Kind: ds.CheckboxField, ID: "flows-unclassified", Name: FieldUnclassified, Label: ds.M(i18n.CashFilterUnclassified), Checked: f.Unclassified},
		cashSelect("flows-certainty", FieldCertainty, i18n.CashFilterCertainty, i18n.CashCertaintyAll, cashCertainties, CashCertainties, f.Certainty),
		ds.Field{Kind: ds.CheckboxField, ID: "flows-blocked", Name: FieldBlocked, Label: ds.M(i18n.CashFilterBlocked), Checked: f.Blocked})}
}

// cashFlowsPage fills the list: without a currency, the form that names one.
func cashFlowsPage(fp ForecastFlowsPage) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashForecastTitle), Href: fp.Forecast},
		{Label: ds.M(i18n.CashFlowsTitle)}}, Title: ds.M(i18n.CashFlowsTitle), Sub: ds.M(i18n.CashFlowsLead)}, Filters: cashFlowFilters(fp.Filters)}
	if m := fp.message(); m != nil {
		p.Notice = m
		return p
	}
	if fp.Flows == nil {
		p.Notice = ds.Empty{Title: ds.M(i18n.CashFlowsChoose), Body: ds.M(i18n.CashFlowsChooseBody)}
		return p
	}
	l := *fp.Flows
	p.Header.Facts = cashRead(l.ReadDate, l.TimeZone)
	p.Filters.Summary = ds.M(i18n.CashFlowCount, l.Count)
	p.Table = cashFlowsTable(l)
	return p
}

// cashFlowsTable is a page of flows, and under them the API's total of the
// shares the forecast counts on every page.
func cashFlowsTable(l ForecastFlowList) ds.Table {
	t := reportTable(i18n.CashFlowsTitle, i18n.CashFlowsEmpty, l.More, reportCol(i18n.CashDay), reportCol(i18n.CashSource),
		reportCol(i18n.CashCertainty), reportCol(i18n.CashPartner), reportCol(i18n.CashDocuments), reportNum(i18n.CashAmount), reportNum(i18n.CashShare))
	for _, r := range l.Rows {
		certainty := cashFlowTags(r.Certainty, r.Late)
		if !r.Counted {
			certainty = ds.Group(certainty, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CashNotCounted)})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.Date), labelMsg(r.Source), certainty, party(r.Partner), cashFlowDocuments(r),
			money(r.Amount), money(r.Share)}})
	}
	if len(l.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.CashFlowsTotal), nil, nil, nil, nil, nil, money(l.Total)}
	}
	return t
}

// cashFlowDocuments are a flow's documents, each by what it is and its
// number, and how many more the API counted.
func cashFlowDocuments(r ForecastFlowRow) templ.Component {
	if len(r.Documents) == 0 && r.Further == 0 {
		return none
	}
	var parts []templ.Component
	for _, d := range r.Documents {
		parts = append(parts, labelMsg(d.Kind), ds.Value(" "), code(d.Number), ds.Value(" "))
	}
	if r.Further > 0 {
		parts = append(parts, ds.M(i18n.CashMoreDocuments, r.Further))
	}
	return ds.Group(parts...)
}
