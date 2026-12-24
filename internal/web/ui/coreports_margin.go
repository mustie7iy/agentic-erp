package ui

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The margin report (getMarginReport, ADR-0075 §1-§4) and net revenue by
// profitability segment (getProfitabilityReport, ADR-0075 §6): a page of
// the API's rows with the totals of the whole selection, which it gives
// on every page, each figure in the company's currency as it wrote it.

// CoReportMarginRow is a profit center's revenue, cost of sales and
// margin; Unassigned is the row of the lines that carry no profit center.
type CoReportMarginRow struct {
	Code, Name, Path             string
	Unassigned                   bool
	Revenue, CostOfSales, Margin Money
}

// CoReportMargin is the margin report the API returned: its currency and
// periods, whether the company's chart names its cost of sales accounts
// (and which), the totals and a page of rows.
type CoReportMargin struct {
	Currency     string
	From, To     int32
	Named        bool
	CostAccounts []string
	Totals       CoReportMarginRow
	Rows         []CoReportMarginRow
}

// CoReportMarginPage is the margin report's page: its filters, and the
// report, or why there is none.
type CoReportMarginPage struct {
	Filters CoReportFilters
	State   CoReportState
	Margin  *CoReportMargin
	More    string
}

// CoReportMarginReport is a company's revenue, cost of sales and margin by
// profit center over periods of a fiscal year, the margin of the page's
// rows as a chart.
func CoReportMarginReport(s Shell, pg CoReportMarginPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportMarginTitle, i18n.CoReportMarginLead, nil, "", nil), Filters: coReportFilterBar(pg.Filters)}
	p.Header.Actions = coLevelsLink("co-node-levels", i18n.CoLevelsNodesTitle, NodeLevelsPath, pg.Filters.Keep)
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	m := pg.Margin
	if m == nil { // a filter's own error says why
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoReportCurrency), Value: ds.Code(m.Currency)},
		ds.Fact{Label: ds.M(i18n.CoReportCostAccounts), Value: coReportCostAccounts(m)})
	var notices []templ.Component
	if !m.Named {
		notices = append(notices, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CoReportUnnamed), Body: ds.M(i18n.CoReportUnnamedBody)})
	}
	p.Notice = ds.Group(append(notices, coReportMarginChart(*m))...)
	p.Table = coReportMarginTable(*m, pg.More)
	return Screen(s, p)
}

// coReportCostAccounts are the accounts counted as cost of sales, or the
// word for none.
func coReportCostAccounts(m *CoReportMargin) templ.Component {
	if len(m.CostAccounts) == 0 {
		return ds.M(i18n.LineNone)
	}
	out := make([]templ.Component, 0, len(m.CostAccounts))
	for i, a := range m.CostAccounts {
		if i > 0 {
			out = append(out, ds.Value(" "))
		}
		out = append(out, ds.Code(a))
	}
	return ds.Group(out...)
}

// coReportMarginName is a row's profit center by its code, linked to its
// page when the person may open it, or the row of the lines without one.
func coReportMarginName(r CoReportMarginRow) []templ.Component {
	if r.Unassigned {
		return []templ.Component{ds.M(i18n.CoReportUnassigned), none}
	}
	return coReportCenter(r.Code, r.Path, r.Name)
}

// coReportMarginTable is a page of the margin report, the totals of the
// whole selection in its foot.
func coReportMarginTable(m CoReportMargin, more string) ds.Table {
	t := reportTable(i18n.CoReportMarginTitle, i18n.CoReportMarginEmpty, more, reportCol(i18n.CoReportProfitCenter), reportCol(i18n.CoReportName),
		reportNum(i18n.CoReportRevenue), reportNum(i18n.CoReportCostOfSales), reportNum(i18n.CoReportMargin))
	for _, r := range m.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: append(coReportMarginName(r), money(r.Revenue), money(r.CostOfSales), money(r.Margin))})
	}
	if len(m.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.CoReportTotal), none, money(m.Totals.Revenue), money(m.Totals.CostOfSales), money(m.Totals.Margin)}
	}
	return t
}

// coReportMarginChart is the margin of each of the page's rows, a bar per
// profit center at its whole units, below zero where the cost of sales is
// above the revenue, the exact amount in its tooltip and table.
func coReportMarginChart(m CoReportMargin) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		chart := ds.SignedChart{Title: ds.M(i18n.CoReportMarginChart, m.Currency), Sub: ds.M(i18n.CoReportMarginChartSub),
			Category: ds.M(i18n.CoReportProfitCenter), Series: ds.M(i18n.CoReportMargin)}
		for _, r := range m.Rows {
			label := r.Code
			if r.Unassigned {
				label = ds.M(i18n.CoReportUnassigned).String(ctx)
			}
			chart.Points = append(chart.Points, ds.SignedPoint{Label: label, Value: wholeUnits(r.Margin.Amount), Exact: money(r.Margin)})
		}
		return chart.Render(ctx, w)
	})
}

// CoReportProfitRow is a profitability segment, a customer and an item key
// ("" for the items without one): its gross value, discounts, credit
// memos, net revenue, cost of sales and margin as the API gave them.
type CoReportProfitRow struct {
	Number, Name, Path, ItemKey string
	Gross, Discounts, Credits   Money
	Net, CostOfSales, Margin    Money
}

// CoReportProfitability is the profitability report the API returned: its
// currency, periods and their dates, the documents in another currency it
// left out, the totals and a page of segments.
type CoReportProfitability struct {
	Currency         string
	From, To         int32
	DateFrom, DateTo time.Time
	Foreign          int32
	Totals           CoReportProfitRow
	Rows             []CoReportProfitRow
}

// CoReportProfitPage is the profitability report's page: its filters, and
// the report, or why there is none.
type CoReportProfitPage struct {
	Filters CoReportFilters
	State   CoReportState
	Report  *CoReportProfitability
	More    string
}

// CoReportProfitability is a company's net revenue, cost of sales and
// margin by customer and item key over regular periods of a fiscal year.
func CoReportProfitabilityReport(s Shell, pg CoReportProfitPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportProfitTitle, i18n.CoReportProfitLead, nil, "", nil), Filters: coReportFilterBar(pg.Filters)}
	p.Header.Actions = coLevelsLink("co-segment-levels", i18n.CoLevelsSegmentsTitle, SegmentLevelsPath, pg.Filters.Keep)
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	r := pg.Report
	if r == nil { // a filter's own error says why
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoReportDates), Value: ds.M(i18n.CoReportDateRange,
		r.DateFrom.Format(time.DateOnly), r.DateTo.Format(time.DateOnly))}, ds.Fact{Label: ds.M(i18n.CoReportCurrency), Value: ds.Code(r.Currency)})
	var notices []templ.Component
	if r.Foreign > 0 {
		notices = append(notices, ds.Message{Title: ds.M(i18n.CoReportForeign, r.Foreign), Body: ds.M(i18n.CoReportForeignBody)})
	}
	p.Notice = ds.Group(append(notices, coReportProfitScatter(*r))...)
	p.Table = coReportProfitTable(*r, pg.More)
	return Screen(s, p)
}

// coReportProfitScatter places each of the page's segments by its net
// revenue across and its margin up (PO 11 Dec 2026, the design system's
// complex charts): the segments that sell much at a thin margin, or at a
// loss, stand apart from the rest, which a column of margins does not
// show. A segment is its customer's number and name and its item key; it
// stands at its amounts' whole units, the exact amounts in its tooltip
// and the table.
func coReportProfitScatter(r CoReportProfitability) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		c := ds.Scatter{Title: ds.M(i18n.CoReportProfitChart, r.Currency), Sub: ds.M(i18n.CoReportProfitChartSub), Category: ds.M(i18n.CoReportSegment),
			X: ds.M(i18n.CoReportNet), Y: ds.M(i18n.CoReportMargin)}
		for _, s := range r.Rows {
			key := ds.M(i18n.CoReportNoItemKey).String(ctx)
			if s.ItemKey != "" {
				key = s.ItemKey
			}
			c.Points = append(c.Points, ds.ScatterPoint{Label: strings.TrimSpace(s.Number+" "+s.Name) + " · " + key, X: wholeUnits(s.Net.Amount),
				Y: wholeUnits(s.Margin.Amount), ExactX: money(s.Net), ExactY: money(s.Margin)})
		}
		return c.Render(ctx, w)
	})
}

// coReportProfitTable is a page of the segments, the totals of the whole
// selection in its foot.
func coReportProfitTable(r CoReportProfitability, more string) ds.Table {
	t := reportTable(i18n.CoReportProfitTitle, i18n.CoReportProfitEmpty, more, reportCol(i18n.CoReportCustomer), reportCol(i18n.CoReportItemKey),
		reportNum(i18n.CoReportGross), reportNum(i18n.CoReportDiscounts), reportNum(i18n.CoReportCredits), reportNum(i18n.CoReportNet),
		reportNum(i18n.CoReportCostOfSales), reportNum(i18n.CoReportMargin))
	for _, s := range r.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{coReportCustomer(s), coReportItemKey(s.ItemKey), money(s.Gross), money(s.Discounts),
			money(s.Credits), money(s.Net), money(s.CostOfSales), money(s.Margin)}})
	}
	if len(r.Rows) > 0 {
		x := r.Totals
		t.Foot = []templ.Component{ds.M(i18n.CoReportTotal), none, money(x.Gross), money(x.Discounts), money(x.Credits), money(x.Net), money(x.CostOfSales),
			money(x.Margin)}
	}
	return t
}

// coReportCustomer is a segment's customer by name over its number, the
// name linked to the customer's page when the person may open it.
func coReportCustomer(s CoReportProfitRow) templ.Component {
	if s.Path == "" {
		return partyCell(PartyName{Number: s.Number, Name: s.Name})
	}
	return ds.Group(ds.DataLink{Text: s.Name, Href: s.Path}, ds.Value(" "), ds.Code(s.Number))
}

// coReportItemKey is a segment's item key, or the word for the items
// billed without one.
func coReportItemKey(k string) templ.Component {
	if k == "" {
		return ds.M(i18n.CoReportNoItemKey)
	}
	return ds.Code(k)
}
