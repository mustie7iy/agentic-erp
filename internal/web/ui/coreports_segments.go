package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The contribution margin by profitability segment
// (getSegmentMarginReport, ADR-0075 As built V157) and the margin by
// levels and account groups (getMarginLevelReport, As built V163), beside
// the margin and the profitability reports: the API's rows and totals as
// it wrote them, in the company's currency.

// The reports' pages, at the top level.
const (
	SegmentMarginPath = "/segment-margin"
	MarginLevelsPath  = "/margin-levels"
)

// FieldCoReportItemKey narrows the segment margin to an item key's
// segments.
const FieldCoReportItemKey = "item_key"

// CoReportSegmentRow is a profitability segment's revenue, cost of sales
// and contribution margin, with its characteristics ("" for those it has
// none of); Unassigned is the row of the lines that carry no segment.
type CoReportSegmentRow struct {
	Number, Name, Path           string
	ItemKey, Region, SalesOrg    string
	ProductGroup                 string
	Unassigned                   bool
	Revenue, CostOfSales, Margin Money
}

// CoReportSegments is the segment margin the API returned: its currency,
// whether the company's chart names cost of sales accounts (and which),
// the totals of the whole selection and a page of segments.
type CoReportSegments struct {
	Currency     string
	Named        bool
	CostAccounts []string
	Totals       CoReportMarginRow
	Rows         []CoReportSegmentRow
}

// CoReportSegmentPage is the segment margin's page: its filters, and the
// report, or why there is none.
type CoReportSegmentPage struct {
	Filters CoReportFilters
	State   CoReportState
	Report  *CoReportSegments
	More    string
}

// CoReportSegmentMargin is a company's revenue, cost of sales and
// contribution margin by profitability segment over periods of a fiscal
// year, of every segment or of a customer's or an item key's.
func CoReportSegmentMargin(s Shell, pg CoReportSegmentPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportSegTitle, i18n.CoReportSegLead, nil, "", nil), Filters: coReportFilterBar(pg.Filters)}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	r := pg.Report
	if r == nil { // a filter's own error says why
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoReportCurrency), Value: ds.Code(r.Currency)},
		ds.Fact{Label: ds.M(i18n.CoReportCostAccounts), Value: coReportCostAccounts(&CoReportMargin{CostAccounts: r.CostAccounts})})
	if !r.Named {
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CoReportUnnamed), Body: ds.M(i18n.CoReportUnnamedBody)}
	}
	p.Table = coReportSegmentTable(*r, pg.More)
	return Screen(s, p)
}

// coReportSegmentTable is a page of the segments, the totals of the whole
// selection in its foot.
func coReportSegmentTable(r CoReportSegments, more string) ds.Table {
	t := reportTable(i18n.CoReportSegTitle, i18n.CoReportSegEmpty, more, reportCol(i18n.CoReportCustomer), reportCol(i18n.CoReportItemKey),
		reportCol(i18n.CoReportSegRegion), reportCol(i18n.CoReportSegSalesOrg), reportCol(i18n.CoReportSegProductGroup),
		reportNum(i18n.CoReportRevenue), reportNum(i18n.CoReportCostOfSales), reportNum(i18n.CoReportSegMargin))
	for _, s := range r.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: append(coReportSegmentKey(s), money(s.Revenue), money(s.CostOfSales), money(s.Margin))})
	}
	if len(r.Rows) > 0 {
		x := r.Totals
		t.Foot = []templ.Component{ds.M(i18n.CoReportTotal), none, none, none, none, money(x.Revenue), money(x.CostOfSales), money(x.Margin)}
	}
	return t
}

// coReportSegmentKey are a segment's characteristics: its customer, item
// key, region, sales organization and product group, each none where the
// segment has none; the lines without a segment say so in the first.
func coReportSegmentKey(s CoReportSegmentRow) []templ.Component {
	if s.Unassigned {
		return []templ.Component{ds.M(i18n.CoReportSegUnassigned), none, none, none, none}
	}
	customer := none
	if s.Number != "" {
		customer = coReportCustomer(CoReportProfitRow{Number: s.Number, Name: s.Name, Path: s.Path})
	}
	return []templ.Component{customer, coCode(s.ItemKey), coCode(s.Region), coCode(s.SalesOrg), coCode(s.ProductGroup)}
}

// coCode is a characteristic's code, or an empty cell for one a segment
// has none of: ds.Table leaves out a column empty on every row.
func coCode(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Code(s)
}

// The kinds of a margin level report's line.
const (
	CoLevelGroup = "group"
	CoLevelLevel = "level"
)

// CoReportLevelLine is a line of the margin levels: an account group with
// its accounts and whether they are revenue, or a margin level; Kind is
// the API's word, CoLevelGroup or CoLevelLevel (another is shown by its
// word).
type CoReportLevelLine struct {
	Kind, Code, Name string
	Revenue          bool
	Accounts         []string
	Amount           Money
}

// CoReportLevels is the margin by levels the API returned: its currency,
// whether the company's chart names account groups, the lines in the
// configuration's order, what no group holds and the period's result.
type CoReportLevels struct {
	Currency     string
	Named        bool
	Lines        []CoReportLevelLine
	NotGrouped   Money
	PeriodResult Money
}

// CoReportLevelPage is the margin levels' page: its filters, and the
// report, or why there is none.
type CoReportLevelPage struct {
	Filters CoReportFilters
	State   CoReportState
	Report  *CoReportLevels
}

// CoReportMarginLevels is a company's margin by levels over periods of a
// fiscal year: each account group's amount and each margin level after
// the groups that close it, then what no group holds and the period's
// result, as the API computed them.
func CoReportMarginLevels(s Shell, pg CoReportLevelPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportLevelTitle, i18n.CoReportLevelLead, nil, "", nil), Filters: coReportFilterBar(pg.Filters)}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	r := pg.Report
	if r == nil { // a filter's own error says why
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoReportCurrency), Value: ds.Code(r.Currency)})
	if !r.Named {
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CoReportLevelUnnamed), Body: ds.M(i18n.CoReportLevelUnnamedBody)}
	}
	p.Table = coReportLevelTable(*r)
	return Screen(s, p)
}

// coReportLevelTable is the groups and the levels in their order, then
// the amount no group holds, the period's result in the foot.
func coReportLevelTable(r CoReportLevels) ds.Table {
	t := reportTable(i18n.CoReportLevelTitle, i18n.CoReportLevelEmpty, "", reportCol(i18n.CoReportLevelCode), reportCol(i18n.CoReportName),
		reportCol(i18n.CoReportLevelKind), reportCol(i18n.CoReportLevelAccounts), reportNum(i18n.CoReportLevelAmount))
	for _, l := range r.Lines {
		accounts := coCode(strings.Join(l.Accounts, " "))
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(l.Code), ds.Data(l.Name), coReportLevelKind(l), accounts, money(l.Amount)}})
	}
	t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.M(i18n.CoReportLevelNotGrouped), none,
		ds.Tag{Label: ds.M(i18n.CoReportLevelKindRest), Tone: ds.Neutral}, none, money(r.NotGrouped)}})
	t.Foot = []templ.Component{ds.M(i18n.CoReportLevelResult), none, none, none, money(r.PeriodResult)}
	return t
}

// coReportLevelKind is a line's kind as a tag with its word: a revenue or
// an expense group, or a margin level; another kind by its own word.
func coReportLevelKind(l CoReportLevelLine) ds.Tag {
	switch {
	case l.Kind == CoLevelLevel:
		return ds.Tag{Label: ds.M(i18n.CoReportLevelKindLevel), Tone: ds.Info}
	case l.Kind == CoLevelGroup && l.Revenue:
		return ds.Tag{Label: ds.M(i18n.CoReportLevelKindRevenue), Tone: ds.Success}
	case l.Kind == CoLevelGroup:
		return ds.Tag{Label: ds.M(i18n.CoReportLevelKindExpense), Tone: ds.Neutral}
	}
	return ds.Tag{Label: ds.Raw(l.Kind), Tone: ds.Neutral}
}
