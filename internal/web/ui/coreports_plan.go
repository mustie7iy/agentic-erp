package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Plan against actual and the comparison of two plan versions
// (listCostCenterPlanActual, listProfitCenterPlanActual and the three
// plan comparisons, ADR-0050 §8): a page of the API's rows, each figure
// as it wrote it.

// CoReportPlanActualRow is a center's account in plan against actual: the
// plan, the actual and the variance (actual less plan), and the variance
// in percent of the plan ("" where the plan is zero), as the API gave them.
type CoReportPlanActualRow struct {
	Center, CenterName, CenterPath string
	Account, AccountName           string
	Plan, Actual, Variance         Money
	Percent                        string
}

// CoReportPlanActualPage is plan against actual by cost or profit center:
// its filters, and a page of rows, or why there is none. Read is whether
// the report was read (its table is drawn).
type CoReportPlanActualPage struct {
	Kind    string
	Filters CoReportFilters
	State   CoReportState
	Read    bool
	Rows    []CoReportPlanActualRow
	More    string
}

// CoReportPlanActual is plan against actual by center and account of a
// company's fiscal year in one plan version, with the variance of each of
// the page's rows as a chart.
func CoReportPlanActual(s Shell, pg CoReportPlanActualPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportPlanActualTitle, i18n.CoReportPlanActualLead, planActualViews, pg.Kind, pg.Filters.Keep),
		Filters: coReportFilterBar(pg.Filters)}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	if !pg.Read {
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Notice = coReportVarianceCharts(pg.Rows)
	p.Table = coReportPlanActualTable(pg)
	return Screen(s, p)
}

// coReportCenterLabel is the column that names the rows' centers.
func coReportCenterLabel(kind string) i18n.Key {
	if kind == CoReportProfit {
		return i18n.CoReportProfitCenter
	}
	return i18n.CoReportCostCenter
}

// coReportPlanActualTable is a page of plan against actual.
func coReportPlanActualTable(pg CoReportPlanActualPage) ds.Table {
	t := reportTable(i18n.CoReportPlanActualTitle, i18n.CoReportPlanActualEmpty, pg.More, reportCol(coReportCenterLabel(pg.Kind)),
		reportCol(i18n.CoReportName), reportCol(i18n.CoReportAccount), reportCol(i18n.CoReportAccountName), reportNum(i18n.CoReportPlan),
		reportNum(i18n.CoReportActual), reportNum(i18n.CoReportVariance), reportNum(i18n.CoReportVariancePercent))
	for _, r := range pg.Rows {
		cells := append(coReportCenter(r.Center, r.CenterPath, r.CenterName), ds.Code(r.Account), ds.Data(r.AccountName), money(r.Plan),
			money(r.Actual), money(r.Variance), coReportPercent(r.Percent))
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// coReportVarianceCharts are the variance of each of the page's rows, a
// bar per center and account at its whole units, the exact amount in its
// tooltip and table, below zero where the actual is under the plan: one
// series, so one value axis, and a chart per currency (the company's
// currency alone, as the API reads both sides).
func coReportVarianceCharts(rows []CoReportPlanActualRow) templ.Component {
	var series []spendSeries
	for _, r := range rows {
		series = spendPoint(series, r.Center+" "+r.Account, &r.Variance, len(rows))
	}
	var charts []templ.Component
	for _, s := range series {
		charts = append(charts, ds.SignedChart{Title: ds.M(i18n.CoReportVarianceChart, s.currency), Sub: ds.M(i18n.CoReportVarianceChartSub),
			Category: ds.M(i18n.CoReportCenterAccount), Series: ds.M(i18n.CoReportVariance), Points: s.points})
	}
	return ds.Group(charts...)
}

// CoReportComparisonRow is a center's (or no center's) account in a
// period in two plan versions: each version's amount, the difference
// (the second less the first) and the difference in percent of the
// first ("" where it is zero), and which version has no line, as the API
// gave them.
type CoReportComparisonRow struct {
	Center, CenterName, CenterPath string
	Account, AccountName           string
	Period                         int32
	Amount, Compare, Difference    Money
	Percent                        string
	Missing                        Label // Raw "": both versions have a line
}

// CoReportComparisonAccount is an account's totals over every row the
// filters select.
type CoReportComparisonAccount struct {
	Account, AccountName        string
	Amount, Compare, Difference Money
}

// CoReportComparisonTotals are the totals of every row the filters select,
// overall and per account, as the API gives them with the first page.
type CoReportComparisonTotals struct {
	Amount, Compare, Difference Money
	Accounts                    []CoReportComparisonAccount
}

// CoReportComparisonPage is the comparison of two plan versions by cost or
// profit center or on the accounts planned without one: its filters, a
// page of rows and, on the first page, the totals, or why there are none.
type CoReportComparisonPage struct {
	Kind    string
	Filters CoReportFilters
	State   CoReportState
	Read    bool
	Rows    []CoReportComparisonRow
	Totals  *CoReportComparisonTotals
	More    string
}

// CoReportComparison compares two plan versions of a company's fiscal year
// line by line, with the totals by account above the lines.
func CoReportComparison(s Shell, pg CoReportComparisonPage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportComparisonTitle, i18n.CoReportComparisonLead, comparisonViews, pg.Kind, pg.Filters.Keep),
		Filters: coReportFilterBar(pg.Filters)}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	if !pg.Read {
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	if pg.Totals != nil && len(pg.Totals.Accounts) > 0 {
		p.Notice = coReportComparisonAccounts(*pg.Totals)
	}
	p.Table = coReportComparisonTable(pg)
	return Screen(s, p)
}

// coReportComparisonTable is a page of the comparison's lines, the
// totals of every line in its foot on the first page.
func coReportComparisonTable(pg CoReportComparisonPage) ds.Table {
	var cols []ds.Column
	centers := pg.Kind != CoReportAccount
	if centers {
		cols = append(cols, reportCol(coReportCenterLabel(pg.Kind)), reportCol(i18n.CoReportName))
	}
	cols = append(cols, reportCol(i18n.CoReportAccount), reportCol(i18n.CoReportAccountName), reportNum(i18n.CoReportPeriod),
		reportNum(i18n.CoReportFirstAmount), reportNum(i18n.CoReportSecondAmount), reportNum(i18n.CoReportDifference),
		reportNum(i18n.CoReportDifferencePercent), reportCol(i18n.CoReportMissing))
	t := reportTable(i18n.CoReportComparisonTitle, i18n.CoReportComparisonEmpty, pg.More, cols...)
	for _, r := range pg.Rows {
		var cells []templ.Component
		if centers {
			cells = coReportCenter(r.Center, r.CenterPath, r.CenterName)
		}
		cells = append(cells, ds.Code(r.Account), ds.Data(r.AccountName), number(r.Period), money(r.Amount), money(r.Compare), money(r.Difference),
			coReportPercent(r.Percent), coReportMissing(r.Missing))
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	if pg.Totals != nil && len(pg.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.CoReportTotal)}
		for range len(cols) - 6 { // up to the versions' amounts, the last five columns but two

			t.Foot = append(t.Foot, none)
		}
		t.Foot = append(t.Foot, money(pg.Totals.Amount), money(pg.Totals.Compare), money(pg.Totals.Difference), none, none)
	}
	return t
}

// coReportMissing says which version has no line, nothing when both have.
func coReportMissing(l Label) templ.Component {
	if l.Raw == "" {
		return none
	}
	return labelTag(l, ds.Warning)
}

// coReportComparisonAccounts are the totals per account of every line the
// filters select, as the API gave them with the first page.
func coReportComparisonAccounts(tot CoReportComparisonTotals) templ.Component {
	t := ds.Table{Caption: ds.M(i18n.CoReportAccountTotals), Density: "compact",
		Columns: columns([]i18n.Key{i18n.CoReportAccount, i18n.CoReportAccountName, i18n.CoReportFirstAmount, i18n.CoReportSecondAmount,
			i18n.CoReportDifference}, i18n.CoReportFirstAmount, i18n.CoReportSecondAmount, i18n.CoReportDifference)}
	for _, a := range tot.Accounts {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(a.Account), ds.Data(a.AccountName), money(a.Amount), money(a.Compare),
			money(a.Difference)}})
	}
	return ds.Card{Title: ds.M(i18n.CoReportAccountTotals), Body: t}
}
