package ui

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// coReportComponents are the lane coreports's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func coReportComponents() map[string]templ.Component {
	r := refusal()
	states := map[string]CoReportState{"invalid": {Invalid: true}, "no company": {NoCompany: true}, "no version": {NoVersion: true},
		"no compare": {NoCompare: true}, "refused": {Refusal: &r}}
	out := map[string]templ.Component{
		"CoReportPlanActual":          CoReportPlanActual(signedIn(), coReportPlanActualPage(CoReportCost)),
		"plan/actual by profit":       CoReportPlanActual(signedIn(), coReportPlanActualPage(CoReportProfit)),
		"plan/actual filter error":    CoReportPlanActual(signedIn(), CoReportPlanActualPage{Filters: CoReportFilters{YearError: i18n.CoReportYearInvalid}}),
		"CoReportComparison":          CoReportComparison(signedIn(), coReportComparisonPage(CoReportCost, true)),
		"comparison by profit":        CoReportComparison(signedIn(), coReportComparisonPage(CoReportProfit, false)),
		"comparison on accounts":      CoReportComparison(signedIn(), coReportComparisonPage(CoReportAccount, true)),
		"comparison filter error":     CoReportComparison(signedIn(), CoReportComparisonPage{Filters: CoReportFilters{ToError: i18n.CoReportPeriodOrder}}),
		"CoReportBalances":            CoReportBalances(signedIn(), coReportBalancePage(CoReportCost)),
		"balances by profit":          CoReportBalances(signedIn(), coReportBalancePage(CoReportProfit)),
		"balances filter error":       CoReportBalances(signedIn(), CoReportBalancePage{Filters: CoReportFilters{AccountError: i18n.CoReportAccountUnknown}}),
		"CoReportMarginReport":        CoReportMarginReport(signedIn(), coReportMarginPage(true)),
		"margin unnamed":              CoReportMarginReport(signedIn(), coReportMarginPage(false)),
		"margin filter error":         CoReportMarginReport(signedIn(), CoReportMarginPage{}),
		"CoReportProfitabilityReport": CoReportProfitabilityReport(signedIn(), coReportProfitPage(true)),
		"profitability plain":         CoReportProfitabilityReport(signedIn(), coReportProfitPage(false)),
		"profitability filter error":  CoReportProfitabilityReport(signedIn(), CoReportProfitPage{Filters: CoReportFilters{CustomerError: i18n.CustomerTypedUnknown}}),
	}
	for name, st := range states {
		out["plan/actual "+name] = CoReportPlanActual(signedIn(), CoReportPlanActualPage{State: st})
		out["comparison "+name] = CoReportComparison(signedIn(), CoReportComparisonPage{State: st})
		out["balances "+name] = CoReportBalances(signedIn(), CoReportBalancePage{State: st})
		out["margin "+name] = CoReportMarginReport(signedIn(), CoReportMarginPage{State: st})
		out["profitability "+name] = CoReportProfitabilityReport(signedIn(), CoReportProfitPage{State: st})
	}
	return out
}

// coReportFilters are filters with every field a report may offer: a
// company chosen, the periods, two versions, the centers, a hierarchy and
// the node of a link, an account and a customer.
func coReportFilters(kind string) CoReportFilters {
	return CoReportFilters{Action: PlanActualPath, Companies: []Option{{Value: "c", Text: "Acme GmbH", Selected: true}}, Year: "2026", From: "1", To: "6",
		Versions: []Option{{Value: "v1", Text: "PLAN Plan", Selected: true}}, Compares: []Option{{Value: "v2", Text: "FORECAST Forecast", Selected: true}},
		Kind: kind, Centers: []Option{{Value: "cc", Text: "1000 Admin"}}, Nodes: []Option{{Value: "n", Text: "STANDARD Standard"}}, Node: "n2",
		OtherNode: true, Accounts: true, Account: "520000", Customers: true, Customer: "BP1", Keep: url.Values{FieldCompany: {"c"}, FieldYear: {"2026"}}}
}

// coReportPlanActualPage is plan against actual of two rows, one without a
// percentage (a plan of zero), one with the center linked.
func coReportPlanActualPage(kind string) CoReportPlanActualPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	return CoReportPlanActualPage{Kind: kind, Filters: coReportFilters(kind), Read: true, More: "/plan-actual?page=2", Rows: []CoReportPlanActualRow{
		{Center: "1000", CenterName: "Admin", CenterPath: "/cost-centers/1", Account: "520000", AccountName: "Office", Plan: m("100.00"),
			Actual: m("80.00"), Variance: m("-20.00"), Percent: "-20.00"},
		{Center: "2000", CenterName: "Sales", Account: "530000", AccountName: "Travel", Plan: m("0.00"), Actual: m("15.50"), Variance: m("15.50")},
	}}
}

// coReportComparisonPage is a comparison of a line in both versions and
// one only in the compared one; first adds the totals of the first page.
func coReportComparisonPage(kind string, first bool) CoReportComparisonPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	pg := CoReportComparisonPage{Kind: kind, Filters: coReportFilters(kind), Read: true, Rows: []CoReportComparisonRow{
		{Center: "1000", CenterName: "Admin", CenterPath: "/cost-centers/1", Account: "520000", AccountName: "Office", Period: 1, Amount: m("100.00"),
			Compare: m("110.00"), Difference: m("10.00"), Percent: "10.00"},
		{Center: "1000", CenterName: "Admin", Account: "520000", AccountName: "Office", Period: 2, Amount: m("0.00"), Compare: m("50.00"),
			Difference: m("50.00"), Missing: Label{Key: i18n.CoReportMissingFirst, Raw: "plan_category"}},
	}}
	if first {
		pg.Totals = &CoReportComparisonTotals{Amount: m("100.00"), Compare: m("160.00"), Difference: m("60.00"), Accounts: []CoReportComparisonAccount{
			{Account: "520000", AccountName: "Office", Amount: m("100.00"), Compare: m("160.00"), Difference: m("60.00")}}}
	}
	return pg
}

// coReportBalancePage is a page of balances in two currencies, one row
// with a segment.
func coReportBalancePage(kind string) CoReportBalancePage {
	m := func(a, c string) Money { return Money{a, c} }
	return CoReportBalancePage{Kind: kind, Filters: coReportFilters(kind), Read: true, Rows: []CoReportBalanceRow{
		{Period: 3, Center: "1000", CenterPath: "/cost-centers/1", Segment: "SEG1", Account: "520000 Office", Currency: "EUR", Debit: m("250.00", "EUR"),
			Credit: m("0.00", "EUR"), DebitLocal: m("250.00", "EUR"), CreditLocal: m("0.00", "EUR")},
		{Period: 3, Center: "1000", Account: "0192", Currency: "USD", Debit: m("10.00", "USD"), Credit: m("-2.00", "USD"), DebitLocal: m("9.00", "EUR"),
			CreditLocal: m("-1.80", "EUR")},
	}}
}

// coReportMarginPage is a margin report of a profit center and the lines
// without one; named says the chart names its cost of sales accounts.
func coReportMarginPage(named bool) CoReportMarginPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	mr := &CoReportMargin{Currency: "EUR", From: 1, To: 12, Named: named, Totals: CoReportMarginRow{Revenue: m("500.00"), CostOfSales: m("300.00"),
		Margin: m("200.00")}, Rows: []CoReportMarginRow{
		{Code: "PC1", Name: "North", Path: "/profit-centers/1", Revenue: m("400.00"), CostOfSales: m("300.00"), Margin: m("100.00")},
		{Unassigned: true, Revenue: m("100.00"), CostOfSales: m("200.00"), Margin: m("-100.00")},
	}}
	if named {
		mr.CostAccounts = []string{"600000", "610000"}
	}
	return CoReportMarginPage{Filters: coReportFilters(""), Margin: mr, More: "/margin-report?page=2"}
}

// coReportProfitPage is a profitability report of two segments, one
// without an item key; full links the customer and counts documents in
// another currency.
func coReportProfitPage(full bool) CoReportProfitPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	seg := func(key string) CoReportProfitRow {
		return CoReportProfitRow{Number: "BP1", Name: "Northwind", ItemKey: key, Gross: m("100.00"), Discounts: m("10.00"), Credits: m("5.00"),
			Net: m("85.00"), CostOfSales: m("40.00"), Margin: m("45.00")}
	}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := &CoReportProfitability{Currency: "EUR", From: 1, To: 12, DateFrom: day, DateTo: day.AddDate(1, 0, -1), Totals: seg(""),
		Rows: []CoReportProfitRow{seg(""), seg("K1")}}
	if full {
		r.Foreign = 2
		r.Rows[0].Path = CustomerPath("1")
	}
	return CoReportProfitPage{Filters: coReportFilters(""), Report: r}
}

// TestCoReportViews: plan/actual shows each figure as written, the chart
// of the variance and a center linked only where the page may; the
// comparison says which version lacks a line and totals by account; the
// margin says the cost of sales accounts are not named; the
// profitability counts the documents it left out.
func TestCoReportViews(t *testing.T) {
	ctx := locale(t)
	render := func(c templ.Component) string {
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"plan/actual": {CoReportPlanActual(signedIn(), coReportPlanActualPage(CoReportCost)), []string{"Variance by center and account in EUR",
			`href="/cost-centers/1"`, "(20.00)", "Periods 1 to 6", "PLAN Plan", `href="/plan-actual/profit-centers?fiscal_year=2026&amp;legal_entity_id=c"`,
			"The node of the link"}},
		"comparison": {CoReportComparison(signedIn(), coReportComparisonPage(CoReportCost, true)), []string{"Totals by account",
			"Only in the compared version", "FORECAST Forecast", "160.00"}},
		"accounts": {CoReportComparison(signedIn(), coReportComparisonPage(CoReportAccount, false)), []string{"Accounts without a center"}},
		"margin":   {CoReportMarginReport(signedIn(), coReportMarginPage(false)), []string{"No cost of sales accounts", "Without a profit center"}},
		"named":    {CoReportMarginReport(signedIn(), coReportMarginPage(true)), []string{"600000", "Margin by profit center in EUR"}},
		"profit": {CoReportProfitabilityReport(signedIn(), coReportProfitPage(true)), []string{"2 documents in another currency left out", `href="/customers/1"`, "Without an item key",
			"Net revenue and margin by segment in EUR", `aria-label="BP1 Northwind · Without an item key: Net revenue 85.00 EUR · Margin 45.00 EUR"`,
			`aria-label="BP1 Northwind · K1: Net revenue 85.00 EUR · Margin 45.00 EUR"`}},
	} {
		got := render(tc.c)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
	if got := render(CoReportComparison(signedIn(), coReportComparisonPage(CoReportAccount, false))); strings.Contains(got, "Totals by account") {
		t.Errorf("a later page of the comparison: got the totals, want them on the first page only")
	}
}

// TestCoReportPaths: a report's address keeps its query, empty values left
// out, and does not change the query it was given.
func TestCoReportPaths(t *testing.T) {
	if got := ChosenText([]Option{{Value: "a", Text: "A"}}); got != "" {
		t.Errorf("no option chosen: got %q, want none", got)
	}
	q := url.Values{FieldCompany: {"c"}, FieldPlanVersion: {""}}
	if got, want := CoReportFor(PlanActualProfitPath, q), "/plan-actual/profit-centers?legal_entity_id=c"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, kept := q[FieldPlanVersion]; !kept {
		t.Errorf("the query given: got its empty version removed, want it unchanged")
	}
	for got, want := range map[i18n.Key]i18n.Key{coReportPeriods("", "").Key: i18n.CoReportEveryPeriod,
		coReportPeriods("2", "").Key: i18n.CoReportPeriodsFrom, coReportPeriods("", "3").Key: i18n.CoReportPeriodsTo} {
		if got != want {
			t.Errorf("periods: got %q, want %q", got, want)
		}
	}
}
