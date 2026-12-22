package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// scr141Components are the screens lane scr141 added for what batches 140
// and 141 built, with the variants their branches need: components()
// takes them in, so TestComponentsRender runs every branch.
func scr141Components() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"CoReportSegmentMargin": CoReportSegmentMargin(signedIn(), coReportSegmentPage(true)),
		"segments unnamed":      CoReportSegmentMargin(signedIn(), coReportSegmentPage(false)),
		"segments filter error": CoReportSegmentMargin(signedIn(), CoReportSegmentPage{}),
		"segments refused":      CoReportSegmentMargin(signedIn(), CoReportSegmentPage{State: CoReportState{Refusal: &r}}),
		"CoReportMarginLevels":  CoReportMarginLevels(signedIn(), coReportLevelPage(true)),
		"levels unnamed":        CoReportMarginLevels(signedIn(), coReportLevelPage(false)),
		"levels filter error":   CoReportMarginLevels(signedIn(), CoReportLevelPage{}),
		"levels refused":        CoReportMarginLevels(signedIn(), CoReportLevelPage{State: CoReportState{NoCompany: true}}),
	}
	return out
}

// coReportSegmentPage is a segment margin of a customer's segment with
// every characteristic, an item key's alone and the lines without a
// segment; named says the chart names its cost of sales accounts.
func coReportSegmentPage(named bool) CoReportSegmentPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	f := coReportFilters("")
	f.ItemKeys, f.ItemKey = true, "K1"
	r := &CoReportSegments{Currency: "EUR", Named: named, Totals: CoReportMarginRow{Revenue: m("500.00"), CostOfSales: m("300.00"), Margin: m("200.00")},
		Rows: []CoReportSegmentRow{
			{Number: "BP1", Name: "Northwind", Path: CustomerPath("1"), ItemKey: "K1", Region: "BY", SalesOrg: "S100", ProductGroup: "PG7",
				Revenue: m("400.00"), CostOfSales: m("300.00"), Margin: m("100.00")},
			{ItemKey: "K2", Revenue: m("0.00"), CostOfSales: m("0.00"), Margin: m("0.00")},
			{Unassigned: true, Revenue: m("100.00"), CostOfSales: m("0.00"), Margin: m("100.00")},
		}}
	if named {
		r.CostAccounts = []string{"600000"}
	}
	return CoReportSegmentPage{Filters: f, Report: r, More: SegmentMarginPath + "?page=2"}
}

// coReportLevelPage is a margin by levels of a revenue group, an expense
// group, a level and a line of a kind the page does not know; named says
// the chart names its groups.
func coReportLevelPage(named bool) CoReportLevelPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	r := &CoReportLevels{Currency: "EUR", Named: named, NotGrouped: m("-20.00"), PeriodResult: m("480.00")}
	if named {
		r.Lines = []CoReportLevelLine{{Kind: CoLevelGroup, Code: "REV", Name: "Revenue", Revenue: true, Accounts: []string{"400000"}, Amount: m("900.00")},
			{Kind: CoLevelGroup, Code: "COGS", Name: "Cost", Accounts: []string{"500000", "510000"}, Amount: m("400.00")},
			{Kind: CoLevelLevel, Code: "M1", Name: "Margin I", Amount: m("500.00")}, {Kind: "subtotal", Code: "X", Name: "Other", Amount: m("0.00")}}
	}
	return CoReportLevelPage{Filters: coReportFilters(""), Report: r}
}

// TestScr141Views: the segment margin shows every characteristic, links
// the customer and offers the item key; the margin levels tag each line
// by its kind, a kind unknown by its word, and close with the result.
func TestScr141Views(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"segments": {CoReportSegmentMargin(signedIn(), coReportSegmentPage(true)), []string{`href="/customers/1"`, "S100", "PG7", "Without a segment",
			`name="item_key"`, "600000"}},
		"levels": {CoReportMarginLevels(signedIn(), coReportLevelPage(true)), []string{"Revenue group", "Expense group", "Margin level", "subtotal",
			"500000 510000", "Period result", "Not grouped"}},
		"unnamed": {CoReportMarginLevels(signedIn(), coReportLevelPage(false)), []string{"No account groups"}},
	} {
		var b strings.Builder
		if err := tc.c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}
