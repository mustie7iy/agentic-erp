package ui

import (
	"context"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Purchasing's analysis: the spend by supplier and month, under and off contract, and the suppliers' delivery performance (batch 118, lane spend; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Spend. This file holds the
// spend's dashboard; spend_delivery.go the delivery performance. Every
// figure is the API's (ADR-0044): the views add none up and convert none,
// and two currencies never share a figure or a chart.

// SpendPath is the spend's dashboard.
const SpendPath = purchasingPath + "/spend"

// DeliveryPerformancePath is the suppliers' delivery performance.
const DeliveryPerformancePath = purchasingPath + "/delivery-performance"

// The delivery performance's filters besides FieldFrom and FieldTo: the
// plant by its id, as the API's parameter is named, and the material by
// its number, which a person can type.
const (
	FieldPlant    = "plant_id"
	FieldMaterial = "material"
)

// SpendFor is one of the lane's addresses with the query, "" values left
// out.
func SpendFor(base string, q url.Values) string { return listPath(base, q) }

// SpendSources are where an answer of the analytics came from, in the
// catalog's words; another is shown as the API writes it.
var SpendSources = map[string]i18n.Key{"store": i18n.SpendSourceStore, "database": i18n.SpendSourceDatabase}

// SpendFilters are the dashboard's filters as chosen: the company (every
// one the person may read when none is) and the fiscal year (every year
// when none is), chosen from the fiscal years' list (Years, ADR-0087).
type SpendFilters struct {
	Companies []Option // nil: the companies could not be listed, so no choice is offered
	Year      string
	Years     Lookup
	YearError i18n.Key
}

// SpendPage is the spend's dashboard: the filters, and the figures or
// the API's refusal.
type SpendPage struct {
	Filters SpendFilters
	Invalid bool // the address names a company that is none
	Refusal *Refusal
	Figures *SpendFigures
}

// SpendFigures are the three answers of the analytics: each currency's
// totals, the suppliers with the most spend and the fiscal months. Cut
// says how many rows the workspace asked for at most when the answer
// held that many, so there may be more; 0 when it held fewer.
type SpendFigures struct {
	Lineage    SpendLineage
	Totals     []SpendTotal
	Vendors    []SpendVendor
	VendorsCut int
	Months     []SpendMonth
	MonthsCut  int
}

// SpendLineage is what the totals' answer says of itself: where it was
// read, as of when, the latest posting date read, and each metric's
// definition in the API's own words.
type SpendLineage struct {
	Source      Label
	AsOf        time.Time
	DataThrough string
	Definitions []SpendDefinition
}

// SpendDefinition is a metric by the API's label and description, shown
// as data.
type SpendDefinition struct{ Label, Description string }

// SpendTotal is a currency's spend; an amount the API could not compute
// is nil.
type SpendTotal struct {
	Currency         string
	Spend, Under, Of *Money // Of is the spend off contract
}

// SpendVendor is a supplier's spend in a currency. Path is the suppliers'
// list narrowed to its number ("" for a person who may not read
// suppliers): the analytics name a supplier by its number, not its id.
type SpendVendor struct {
	Number, Name, Path, Currency string
	Spend, Under, Of             *Money
}

// SpendMonth is a fiscal month's spend in a currency.
type SpendMonth struct {
	Year, Month, Currency string
	Spend, Under          *Money
}

// Spend is the spend's dashboard (ADR-0044 As built T91b): each
// currency's spend, under and off contract, as tiles; the suppliers with
// the most spend and the fiscal months as charts, a pair per currency,
// and as tables; and what the figures cover, in the API's words.
func Spend(s Shell, sp SpendPage) templ.Component { return Screen(s, spendPage(sp)) }

// spendPage fills the dashboard.
func spendPage(sp SpendPage) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.SpendTitle), Sub: ds.M(i18n.SpendLead)}, Notice: spendNotice(sp)}
	if sp.Figures == nil {
		return p
	}
	f := *sp.Figures
	period := spendPeriod(sp.Filters.Year)
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SpendPeriod), Value: period},
		{Label: ds.M(i18n.SpendSource), Value: labelMsg(f.Lineage.Source)}, {Label: ds.M(i18n.SpendAsOf), Value: ds.DateTime(f.Lineage.AsOf)},
		{Label: ds.M(i18n.SpendDataThrough), Value: code(f.Lineage.DataThrough)}}}
	for _, t := range f.Totals {
		p.Tiles = append(p.Tiles, spendTiles(t, period)...)
	}
	p.Cards = append(spendCharts(f, sp.Filters.Year),
		ds.Card{Title: ds.M(i18n.SpendVendorsTitle), Body: spendVendorsTable(f.Vendors), Foot: spendCut(f.VendorsCut), Span: 12},
		ds.Card{Title: ds.M(i18n.SpendMonthsTitle), Body: spendMonthsTable(f.Months), Foot: spendCut(f.MonthsCut), Span: 12},
		ds.Card{Title: ds.M(i18n.SpendCoverTitle), Body: spendCover(f.Lineage.Definitions), Span: 12})
	return p
}

// spendNotice is the filters, then what stands in the figures' place, if
// anything does.
func spendNotice(sp SpendPage) templ.Component {
	bar := ds.FilterBar{Action: SpendPath, Clear: SpendPath}
	if sp.Filters.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("spend-company", sp.Filters.Companies))
	}
	bar.Fields = append(bar.Fields, filtered(msgError(ds.Field{ID: "spend-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.SpendYearHint),
		Value: sp.Filters.Year, Attrs: templ.Attributes{"inputmode": "numeric"}}, sp.Filters.YearError), sp.Filters.Years.Filter(sp.Filters.Year, i18n.InvoicesStatusAll)))
	switch {
	case sp.Invalid:
		return ds.Group(bar, reportInvalid())
	case sp.Refusal != nil:
		return ds.Group(bar, RefusalMessage(*sp.Refusal))
	}
	return bar
}

// spendPeriod says which fiscal years the figures are of.
func spendPeriod(year string) ds.Msg {
	if year == "" {
		return ds.M(i18n.SpendPeriodAll)
	}
	return ds.M(i18n.SpendPeriodYear, year)
}

// spendTiles are a currency's spend and its parts under and off contract,
// each as the API wrote it; one it could not compute has no tile.
func spendTiles(t SpendTotal, period ds.Msg) []ds.Stat {
	var tiles []ds.Stat
	for _, part := range []struct {
		label i18n.Key
		m     *Money
	}{{i18n.SpendSpend, t.Spend}, {i18n.SpendUnder, t.Under}, {i18n.SpendOff, t.Of}} {
		if part.m != nil {
			tiles = append(tiles, cashTile(ds.M(part.label), *part.m, period, 4))
		}
	}
	return tiles
}

// spendSeries are a chart's points in one currency.
type spendSeries struct {
	currency string
	points   []ds.SignedPoint
}

// spendPoint puts an amount into its currency's series, in the order the
// currencies first appear, up to most points a series; an amount the API
// could not compute is no point. A bar stands at the amount's whole
// units, the exact amount in its tooltip and its table; an amount below
// zero (credit memos above the invoices) is a bar below the zero line,
// which is why the charts are signed ones (ds.SignedChart).
func spendPoint(series []spendSeries, label string, m *Money, most int) []spendSeries {
	if m == nil {
		return series
	}
	at := -1
	for i := range series {
		if series[i].currency == m.Currency {
			at = i
		}
	}
	if at < 0 {
		series, at = append(series, spendSeries{currency: m.Currency}), len(series)
	}
	if len(series[at].points) < most {
		series[at].points = append(series[at].points, ds.SignedPoint{Label: label, Value: wholeUnits(m.Amount), Exact: money(*m)})
	}
	return series
}

// spendCharts are the charts per currency: the spend under and off
// contract, the fiscal months, named with their year when the figures
// are of every year, then the suppliers as a treemap.
func spendCharts(f SpendFigures, year string) []templ.Component {
	var months []spendSeries
	for _, m := range f.Months {
		label := m.Month
		if year == "" {
			label = m.Year + "-" + m.Month
		}
		months = spendPoint(months, label, m.Spend, len(f.Months))
	}
	var cards []templ.Component
	for _, t := range f.Totals {
		if spendDivides(t) {
			cards = append(cards, spendContractDonut(t, year))
		}
	}
	for _, s := range months {
		cards = append(cards, ds.SignedChart{Title: ds.M(i18n.SpendMonthsChart, s.currency), Sub: spendPeriod(year), Category: ds.M(i18n.SpendMonth),
			Series: ds.M(i18n.SpendSpend), Points: s.points, Span: 6})
	}
	return append(cards, spendTreemaps(f, year)...)
}

// spendDivides reports whether a currency's spend divides into its parts
// under and off contract as a donut can show them: the API gave all three
// and the spend is above zero, and neither part is below zero (credit
// memos above the invoices), which would make the other part's share more
// than the whole.
func spendDivides(t SpendTotal) bool {
	if t.Spend == nil || t.Under == nil || t.Of == nil || wholeUnits(t.Spend.Amount) <= 0 {
		return false
	}
	return !strings.HasPrefix(t.Under.Amount, "-") && !strings.HasPrefix(t.Of.Amount, "-")
}

// spendContractDonut is a currency's spend under contract and off it, the
// two parts the API divides it into, as a donut (PO 11 Dec 2026: donut
// allowed): each part's share of the API's spend beside its exact amount,
// the spend in the middle. It shows what the tiles say as the share the
// contracts cover, the measure of contract compliance. Drawn only when
// the spend divides into them (spendDivides).
func spendContractDonut(t SpendTotal, year string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		var items []ds.Datum
		for _, part := range []struct {
			label i18n.Key
			m     Money
		}{{i18n.SpendUnder, *t.Under}, {i18n.SpendOff, *t.Of}} {
			items = append(items, ds.Datum{Label: ds.M(part.label).String(ctx), Value: wholeUnits(part.m.Amount), Exact: money(part.m)})
		}
		return ds.Donut{Title: ds.M(i18n.SpendContractChart, t.Currency), Sub: spendPeriod(year), Category: ds.M(i18n.SpendContract),
			Series: ds.M(i18n.SpendSpend), Share: ds.M(i18n.SpendContractShare), Items: items, Whole: wholeUnits(t.Spend.Amount), Span: 6}.Render(ctx, w)
	})
}

// spendTreemaps are the suppliers' spend as a treemap per currency, in the
// order the currencies first appear: every supplier of the answer, each
// by its number and name, its share of the currency's spend as the API
// totals it beside its exact amount (it was a bar chart of the eight
// largest; PO 11 Dec 2026, the design system's complex charts). The
// suppliers may be only those with the most spend (VendorsCut), so a
// share is never of the suppliers drawn: without the currency's spend
// above zero, no share is shown, and a cut answer says so under the
// title. A supplier whose spend is at or below zero (credit memos above
// the invoices) is in the treemap's table and not drawn.
func spendTreemaps(f SpendFigures, year string) []templ.Component {
	var currencies []string
	items := map[string][]ds.Datum{}
	for _, v := range f.Vendors {
		if v.Spend == nil {
			continue
		}
		c := v.Spend.Currency
		if _, ok := items[c]; !ok {
			currencies = append(currencies, c)
		}
		label := v.Number
		if v.Name != "" {
			label += " " + v.Name
		}
		items[c] = append(items[c], ds.Datum{Label: label, Value: wholeUnits(v.Spend.Amount), Exact: money(*v.Spend)})
	}
	sub := spendPeriod(year)
	if f.VendorsCut > 0 {
		sub = ds.M(i18n.SpendVendorsChartCut, f.VendorsCut)
	}
	out := make([]templ.Component, 0, len(currencies))
	for _, c := range currencies {
		t := ds.Treemap{Title: ds.M(i18n.SpendVendorsChart, c), Sub: sub, Category: ds.M(i18n.SpendVendor), Series: ds.M(i18n.SpendSpend),
			Items: items[c], Span: 12}
		if whole := spendOf(f.Totals, c); whole > 0 {
			t.Share, t.Whole = ds.M(i18n.SpendShare), whole
		}
		out = append(out, t)
	}
	return out
}

// spendOf is the currency's spend as the API totals it, in whole units;
// zero when the totals do not give it.
func spendOf(totals []SpendTotal, currency string) int64 {
	for _, t := range totals {
		if t.Currency == currency && t.Spend != nil {
			return wholeUnits(t.Spend.Amount)
		}
	}
	return 0
}

// spendCut says under a table that it may not hold every row: the answer
// held as many as were asked for.
func spendCut(limit int) templ.Component {
	if limit == 0 {
		return nil
	}
	return ds.Note{Body: ds.M(i18n.SpendCut, limit), Muted: true}
}

// spendVendor is a supplier's name, which is data: a link to the
// suppliers' list narrowed to its number for a person who may read it.
func spendVendor(name, path string) templ.Component {
	if path == "" || name == "" {
		return party(name)
	}
	return ds.DataLink{Text: name, Href: path}
}

// spendVendorsTable are the suppliers with the most spend, each in its
// currency, in the API's order.
func spendVendorsTable(vendors []SpendVendor) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.SpendVendorsTitle), Density: "compact", Empty: ds.Empty{Icon: "data-pie", Title: ds.M(i18n.SpendEmpty), Body: ds.M(i18n.SpendEmptyBody)},
		Columns: columns([]i18n.Key{i18n.SpendVendorNumber, i18n.SpendVendor, i18n.SpendSpend, i18n.SpendUnder, i18n.SpendOff},
			i18n.SpendSpend, i18n.SpendUnder, i18n.SpendOff)}
	for _, v := range vendors {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(v.Number), spendVendor(v.Name, v.Path), optionalMoney(v.Spend), optionalMoney(v.Under),
			optionalMoney(v.Of)}})
	}
	return t
}

// spendMonthsTable are the fiscal months, each in its currency.
func spendMonthsTable(months []SpendMonth) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.SpendMonthsTitle), Density: "compact", Empty: ds.Empty{Icon: "data-pie", Title: ds.M(i18n.SpendEmpty)},
		Columns: columns([]i18n.Key{i18n.PeriodYear, i18n.SpendMonth, i18n.SpendSpend, i18n.SpendUnder}, i18n.SpendSpend, i18n.SpendUnder)}
	for _, m := range months {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Raw(m.Year), ds.Raw(m.Month), optionalMoney(m.Spend), optionalMoney(m.Under)}})
	}
	return t
}

// spendCover says what the figures cover: that no currency is converted
// or added to another, then each metric as the API names and defines it,
// which is data.
func spendCover(definitions []SpendDefinition) templ.Component {
	t := ds.Table{Caption: ds.M(i18n.SpendCoverTitle), Density: "compact", Columns: columns([]i18n.Key{i18n.SpendMetric, i18n.SpendDefinition})}
	for _, d := range definitions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(d.Label), ds.Data(d.Description)}})
	}
	return ds.Group(ds.Note{Body: ds.M(i18n.SpendCoverBody)}, t)
}
