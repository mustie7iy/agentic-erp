package ui

import (
	"context"
	"io"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ReceivableBucket is one bucket of the aging, as the API returns it: not
// due, overdue from From to To days (To 0 on the last overdue bucket), no
// due date, or a bucket the workspace does not know; its items and their
// amount in the company's currency, a credit item reducing it.
type ReceivableBucket struct {
	Kind     Label
	From, To int32
	Items    int64
	Amount   Money
}

// ReceivableAgingRow is a row of the aging: a customer, linked to its
// statement, or a profit center or segment (Customers counts its
// customers); Code and Name empty on the row of the items without one.
type ReceivableAgingRow struct {
	Statement  string
	Code, Name string
	Customers  int64
	Items      int64
	Amount     Money
	Buckets    []ReceivableBucket
}

// ReceivableAging is the aging the API returned: its company, currency and
// key date, what a row is, the totals of every page and a page of rows.
type ReceivableAging struct {
	CompanyCode, CompanyName string
	Currency                 string
	KeyDate                  time.Time
	// GroupBy is what a row is: ReceivableGroupCustomer, a profit center or
	// a segment.
	GroupBy string
	Totals  ReceivableAgingRow
	Rows    []ReceivableAgingRow
}

// What an aging's row is, as the API names it.
const (
	ReceivableGroupCustomer     = "customer"
	ReceivableGroupProfitCenter = "profit_center"
	ReceivableGroupSegment      = "segment"
)

// ReceivableAgingFilters are the aging's filters as the address holds them,
// each choice among the API's values.
type ReceivableAgingFilters struct {
	Companies    []Option // nil: the companies could not be listed
	KeyDate      string
	KeyDateError i18n.Key
	AgingDays    string // the overdue buckets' last days as typed; "" for the API's
	AgingError   i18n.Key
	OpenOn       string
	Basis        string
	GroupBy      string
}

// ReceivableAgingPage is the aging's page: its filters, and the aging, or
// why there is none.
type ReceivableAgingPage struct {
	Filters   ReceivableAgingFilters
	Aging     *ReceivableAging
	More, CSV string
	NoCompany bool
	Invalid   bool
	Refusal   *Refusal
}

// The aging's choices in the order offered, the API's default first, and
// their words.
var (
	ReceivableOpenOn   = []EnumValue{{"now", i18n.ReceivableOpenNow}, {"key_date", i18n.ReceivableOpenKeyDate}}
	ReceivableBases    = []EnumValue{{"net_due_date", i18n.ReceivableBasisDue}, {"document_date", i18n.ReceivableBasisDocument}}
	ReceivableGroupBys = []EnumValue{{ReceivableGroupCustomer, i18n.ReceivableGroupCustomer}, {ReceivableGroupProfitCenter, i18n.ReceivableGroupProfitCenter},
		{ReceivableGroupSegment, i18n.ReceivableGroupSegment}}
)

// ReceivablesAging is the aging of a company's customer open items on a key
// date (getReceivablesAging, ADR-0063 §10).
func ReceivablesAging(s Shell, ap ReceivableAgingPage) templ.Component {
	return Screen(s, receivablesAgingPage(ap))
}

// receivablesAgingPage fills the list: the company, key date and currency
// in the header, the buckets' chart above the table, a page of rows with
// the totals of every page in its foot, and the download.
func receivablesAgingPage(ap ReceivableAgingPage) ds.ListPage {
	p := ds.ListPage{Header: receivablesHeader(i18n.ReceivableAgingTitle, i18n.ReceivableAgingLead), Filters: receivableAgingFilters(ap.Filters)}
	if st := receivableState(ap.NoCompany, ap.Invalid, ap.Refusal); st != nil {
		p.Notice = st
		return p
	}
	a := ap.Aging
	if a == nil { // a filter's own error says why
		return p
	}
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: receivableCompany(a.CompanyCode, a.CompanyName)},
		{Label: ds.M(i18n.ReceivableKeyDate), Value: ds.Date(a.KeyDate)}, {Label: ds.M(i18n.ReceivableCurrency), Value: ds.Code(a.Currency)}}}
	if a.Totals.Items > 0 {
		p.Notice = receivableBucketChart(*a)
		p.Toolbar = reportDownload(ap.CSV)
	}
	p.Table = receivableAgingTable(*a, ap.More)
	return p
}

// receivableAgingFilters are the aging's filters.
func receivableAgingFilters(f ReceivableAgingFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ReceivablesAgingPath}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("aging-company", FieldCompany, i18n.FilterCompany, f.Companies, ""))
	}
	bar.Fields = append(bar.Fields,
		reportDate("aging-key-date", FieldKeyDate, i18n.ReceivableKeyDate, i18n.ReceivableKeyDateHint, f.KeyDate, f.KeyDateError),
		reportField("aging-days", FieldAgingDays, i18n.AgingDaysField, i18n.AgingDaysHint, f.AgingDays, f.AgingError),
		receivableChoice("aging-open-on", FieldOpenOn, i18n.ReceivableOpenOn, ReceivableOpenOn, f.OpenOn),
		receivableChoice("aging-basis", FieldAgingBasis, i18n.ReceivableBasis, ReceivableBases, f.Basis),
		receivableChoice("aging-group-by", FieldGroupBy, i18n.ReceivableGroupBy, ReceivableGroupBys, f.GroupBy))
	return bar
}

// receivableChoice is a filter chosen among an enumeration's values.
func receivableChoice(id, name string, label i18n.Key, of []EnumValue, chosen string) ds.Field {
	return ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label), Options: choices("", of, chosen)}
}

// receivableAgingTable is a page of the aging's rows, a column per bucket
// in the API's order, and the totals of every page in its foot.
func receivableAgingTable(a ReceivableAging, more string) ds.Table {
	groups := a.GroupBy != ReceivableGroupCustomer
	ident := map[string]i18n.Key{ReceivableGroupProfitCenter: i18n.ReceivableGroupProfitCenter, ReceivableGroupSegment: i18n.ReceivableGroupSegment}[a.GroupBy]
	if ident == "" {
		ident = i18n.ReceivableGroupCustomer
	}
	t := reportTable(i18n.ReceivableAgingTitle, i18n.ReceivableAgingEmpty, more, reportCol(ident), reportCol(i18n.ReceivableName))
	if groups {
		t.Columns = append(t.Columns, reportNum(i18n.ReceivableCustomers))
	}
	t.Columns = append(t.Columns, reportNum(i18n.ReceivableItems))
	for _, b := range a.Totals.Buckets {
		t.Columns = append(t.Columns, ds.Column{Label: receivableBucketLabel(b), Numeric: true})
	}
	t.Columns = append(t.Columns, reportNum(i18n.ReceivableOpenAmount))
	for _, r := range a.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Statement, Cells: receivableAgingCells(r, a.GroupBy, groups)})
	}
	if len(a.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.ReceivableTotal), ds.M(i18n.ReceivableCustomerCount, a.Totals.Customers)}
		if groups {
			t.Foot[1] = none
			t.Foot = append(t.Foot, number(a.Totals.Customers))
		}
		t.Foot = append(t.Foot, receivableFigures(a.Totals)...)
	}
	return t
}

// receivableAgingCells are a row's cells: its customer or center by code and
// name (the row of the items without one says so), how many customers a
// group's items are of, and its figures.
func receivableAgingCells(r ReceivableAgingRow, groupBy string, groups bool) []templ.Component {
	ident, name := code(r.Code), ds.Data(r.Name)
	if groups && r.Code == "" {
		without := i18n.ReceivableWithoutCenter
		if groupBy == ReceivableGroupSegment {
			without = i18n.ReceivableWithoutSegment
		}
		ident, name = ds.M(without), none
	}
	cells := []templ.Component{ident, name}
	if groups {
		cells = append(cells, number(r.Customers))
	}
	return append(cells, receivableFigures(r)...)
}

// receivableFigures are a row's items, its buckets' amounts and its open
// amount, as the API returned them.
func receivableFigures(r ReceivableAgingRow) []templ.Component {
	out := []templ.Component{number(r.Items)}
	for _, b := range r.Buckets {
		out = append(out, money(b.Amount))
	}
	return append(out, money(r.Amount))
}

// receivableBucketLabel is a bucket as a column and the chart name it: not
// due, its days overdue, no due date, or the API's own word.
func receivableBucketLabel(b ReceivableBucket) ds.Msg {
	switch {
	case b.Kind.Key == i18n.AgingOverdue && b.To > 0:
		return ds.M(i18n.ReceivableBucketRange, b.From, b.To)
	case b.Kind.Key == i18n.AgingOverdue:
		return ds.M(i18n.ReceivableBucketOver, b.From-1)
	}
	return labelMsg(b.Kind)
}

// receivableBucketChart is the open amount by bucket of every page, in the
// company's currency: a bar per bucket at its whole units, the exact amount
// in its tooltip and its table; a bucket of credits goes below zero.
func receivableBucketChart(a ReceivableAging) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		chart := ds.SignedChart{Title: ds.M(i18n.ReceivableChartTitle, a.Currency), Sub: ds.M(i18n.ReceivableChartSub, a.KeyDate.Format(time.DateOnly)),
			Category: ds.M(i18n.ReceivableChartBucket), Series: ds.M(i18n.ReceivableOpenAmount), Span: 12}
		for _, b := range a.Totals.Buckets {
			chart.Points = append(chart.Points, ds.SignedPoint{Label: receivableBucketLabel(b).String(ctx), Value: wholeUnits(b.Amount.Amount),
				Exact: money(b.Amount)})
		}
		return chart.Render(ctx, w)
	})
}
