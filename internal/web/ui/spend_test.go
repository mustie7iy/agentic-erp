package ui

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// spendComponents are the lane spend's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func spendComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Spend":               Spend(signedIn(), spendFigures(true)),
		"spend plain":         spendPage(spendFigures(false)),
		"spend empty":         spendPage(SpendPage{Figures: &SpendFigures{}}),
		"spend invalid":       spendPage(SpendPage{Invalid: true}),
		"spend year error":    spendPage(SpendPage{Filters: SpendFilters{Year: "x", YearError: i18n.PeriodYearInvalid}}),
		"spend refused":       spendPage(SpendPage{Refusal: &r}),
		"Delivery":            Delivery(signedIn(), delivery(true)),
		"delivery plain":      deliveryPage(delivery(false)),
		"delivery none":       deliveryPage(DeliveryPage{Performance: &DeliveryPerformance{PlantCode: "P100", From: day, To: day, MinReceipts: 3}}),
		"delivery to choose":  deliveryPage(DeliveryPage{Filters: DeliveryFilters{Plants: []Option{}}, Hint: i18n.SpendDeliveryChoose}),
		"delivery invalid":    deliveryPage(DeliveryPage{Invalid: true}),
		"delivery refused":    deliveryPage(DeliveryPage{Refusal: &r}),
		"delivery date error": deliveryPage(DeliveryPage{Filters: DeliveryFilters{From: "x", FromError: i18n.FilterDateInvalid}}),
	}
}

// spendEUR is an amount in euros as the spend's figures hold one.
func spendEUR(amount string) *Money { return &Money{Amount: amount, Currency: "EUR"} }

// spendFigures is the dashboard: two currencies of every fiscal year,
// one supplier more than a chart draws, a supplier without a name or a
// link, an amount the API could not compute and both tables cut; or one
// currency of one year, a company chosen.
func spendFigures(full bool) SpendPage {
	lineage := SpendLineage{Source: Label{Key: i18n.SpendSourceDatabase}, AsOf: day, DataThrough: "2026-10-21",
		Definitions: []SpendDefinition{{Label: "Spend", Description: "Net amount of the items of posted supplier invoices."}}}
	if !full {
		return SpendPage{Filters: SpendFilters{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Year: "2026",
			Years: listedOf(LookupFiscalYear, ds.Entry{Code: "2026"}, ds.Entry{Code: "2025"})},
			Figures: &SpendFigures{Lineage: lineage, Totals: []SpendTotal{{Currency: "EUR", Spend: spendEUR("300.00"), Under: spendEUR("100.00"), Of: spendEUR("200.00")}},
				Vendors: []SpendVendor{{Number: "BP100057", Name: "Tyrell Office Supply", Currency: "EUR", Spend: spendEUR("300.00"), Under: spendEUR("100.00"), Of: spendEUR("200.00")}},
				Months:  []SpendMonth{{Year: "2026", Month: "3", Currency: "EUR", Spend: spendEUR("300.00"), Under: spendEUR("100.00")}}}}
	}
	lineage.Source = Label{Raw: "cache"}
	f := &SpendFigures{Lineage: lineage, VendorsCut: 25, MonthsCut: 60,
		Totals: []SpendTotal{{Currency: "EUR", Spend: spendEUR("1999999.99"), Under: spendEUR("-0.75"), Of: spendEUR("2000000.74")}, {Currency: "USD", Spend: &Money{"5.00", "USD"}}},
		Months: []SpendMonth{{Year: "2025", Month: "12", Currency: "EUR", Spend: spendEUR("-0.75"), Under: spendEUR("0.00")},
			{Year: "2026", Month: "1", Currency: "EUR", Spend: spendEUR("12.50")}, {Year: "2026", Month: "1", Currency: "USD", Spend: &Money{"5.00", "USD"}}}}
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		f.Vendors = append(f.Vendors, SpendVendor{Number: "BP" + n, Name: "Supplier " + n, Path: "/suppliers?number=BP" + n, Currency: "EUR",
			Spend: spendEUR(n + "00.00"), Under: spendEUR("0.00"), Of: spendEUR(n + "00.00")})
	}
	f.Vendors = append(f.Vendors, SpendVendor{Number: "BP10", Path: "/suppliers?number=BP10", Currency: "USD", Spend: &Money{"5.00", "USD"}},
		SpendVendor{Number: "BP11", Name: "<b>Bold & Co</b>", Currency: "USD"}, SpendVendor{Number: "BP12", Currency: "GBP", Spend: &Money{"7.00", "GBP"}})
	return SpendPage{Filters: SpendFilters{}, Figures: f}
}

// delivery is the delivery performance's page: a measured supplier with
// a link, a thin one without a dated receipt and one of a history the
// workspace does not know, with the totals; or one supplier whose totals
// leave the optional figures out.
func delivery(full bool) DeliveryPage {
	pct, planned, observed := int32(75), int32(5), int32(6)
	measured := DeliveryRow{Path: "/suppliers/s1", Number: "BP100057", Name: "Tyrell Office Supply", Receipts: 4, Dated: 4, OnTime: 3, Percent: &pct,
		Planned: &planned, Observed: 6, Last: day, History: Label{Key: i18n.SpendHistoryMeasured}}
	perf := &DeliveryPerformance{PlantCode: "P100", PlantName: "Toronto plant", Material: "M-100", MaterialDescription: "Copy paper", From: day.AddDate(-1, 0, 1),
		To: day, MinReceipts: 3}
	if !full {
		perf.Rows, perf.Totals = []DeliveryRow{{Number: "BP1", Name: "Thin & Sons", Receipts: 1, Observed: 2, Last: day,
			History: Label{Key: i18n.SpendHistoryThin}}}, DeliveryTotals{Receipts: 1}
		return DeliveryPage{Performance: perf}
	}
	perf.Rows = []DeliveryRow{measured, {Number: "BP2", Name: "Thin & Sons", Receipts: 1, Observed: 2, Last: day, History: Label{Key: i18n.SpendHistoryThin}},
		{Number: "BP3", Name: "New", Receipts: 1, Observed: 1, Last: day, History: Label{Raw: "probation"}}}
	perf.Totals = DeliveryTotals{Receipts: 6, Dated: 4, OnTime: 3, Percent: &pct, Planned: &planned, Observed: &observed}
	return DeliveryPage{Filters: DeliveryFilters{Plants: []Option{{Value: "p1", Text: "P100 Toronto plant", Selected: true}},
		Materials: []Option{{Value: "M-100", Text: "M-100 Copy paper"}}, MaterialList: listedOf(LookupMaterial), Material: "M-100", From: "2025-10-23", To: "2026-10-22"}, Performance: perf}
}

// deliveryMany is the performance of 21 suppliers, one more than the
// chart draws.
func deliveryMany() DeliveryPage {
	d := delivery(false)
	d.Performance.Rows = nil
	for i := range 21 {
		d.Performance.Rows = append(d.Performance.Rows, DeliveryRow{Number: fmt.Sprintf("BP%d", i+1), Name: "S", Receipts: 1, Observed: 3, Last: day,
			History: Label{Key: i18n.SpendHistoryThin}})
	}
	return d
}

// TestSpendScreens: the lane's views say what their data holds: each
// currency's tiles with the amount as the API wrote it, a treemap per
// currency of every supplier with a spend, the exact amounts in the
// charts' tables, the months named with their year when every year is shown, a
// supplier's link, the definitions as data, the rows cut and every state
// without figures; the delivery performance its figures, the totals, the
// tags in words and the dash for what the API leaves out.
func TestSpendScreens(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		view  templ.Component
		wants []string
		lacks []string
	}{
		"spend": {spendPage(spendFigures(true)), []string{`title="1999999.99 EUR"`, `title="-0.75 EUR"`, `title="5.00 USD"`, "Every fiscal year",
			"Spend by supplier in EUR", "Spend by supplier in USD", "Spend by fiscal month in EUR", "Spend by fiscal month in USD", "2025-12", "2026-1",
			`aria-label="BP8 Supplier 8: 800.00 EUR · 0.0%"`, `aria-label="BP9 Supplier 9: 900.00 EUR · 0.0%"`,
			`aria-label="BP10: 5.00 USD · 100.0%"`, `aria-label="BP12: 7.00 GBP"`, "The 25 suppliers with the most spend; there may be more",
			`aria-label="2025-12: Spend (0.75) EUR"`, `href="/suppliers?number=BP1"`, "&lt;b&gt;Bold &amp; Co&lt;/b&gt;", "cache", "2026-10-21",
			"The first 25 rows are shown", "The first 60 rows are shown", "What the figures cover", "Net amount of the items of posted supplier invoices.",
			"never added together"}, []string{"<b>Bold", `aria-label="BP11`, `aria-label="Under contract`, "off contract in USD",
			"Spend under and off contract in EUR"}},
		"spend of a year": {spendPage(spendFigures(false)), []string{"Fiscal year 2026", "Database", `aria-label="3: Spend 300.00 EUR"`, "Acme GmbH",
			`aria-label="Under contract: 100.00 EUR · 33.3%"`, `aria-label="Off contract: 200.00 EUR · 66.6%"`, "Tyrell Office Supply",
			`value="2026"`}, []string{"rows are shown", `href="/suppliers`}},
		"spend empty":   {spendPage(SpendPage{Figures: &SpendFigures{}}), []string{"No spend in this selection", "Choose another company or fiscal year."}, []string{"erp-chart"}},
		"spend invalid": {spendPage(SpendPage{Invalid: true}), []string{"A filter in the address is not valid."}, []string{"What the figures cover"}},
		"spend year": {spendPage(SpendPage{Filters: SpendFilters{Year: "x", YearError: i18n.PeriodYearInvalid}}),
			[]string{"Enter the fiscal year as four digits, for example 2026."}, nil},
		"delivery": {deliveryPage(delivery(true)), []string{"P100", "Toronto plant", "M-100", "Copy paper", `href="/suppliers/s1"`, "75%", "Measured", "Thin history",
			"probation", "All suppliers", "Thin &amp; Sons", `hx-get="/lookups/material"`, `<option value="M-100"`, "Receipts for a measured history",
			"Lead time against plan", `aria-label="BP100057 Tyrell Office Supply: Observed lead time in days 6 · Planned lead time in days 5"`,
			`aria-label="BP2 Thin &amp; Sons: Observed lead time in days 2"`}, nil},
		"delivery many": {deliveryPage(deliveryMany()), []string{"The first 20 suppliers of the table", `aria-label="BP20 S: Observed lead time in days 3"`,
			">BP21<"}, []string{`aria-label="BP21 S:`}},
		"delivery plain": {deliveryPage(delivery(false)), []string{"Thin history", "All suppliers"}, []string{"%", `href="/suppliers/`}},
		"delivery none": {deliveryPage(DeliveryPage{Performance: &DeliveryPerformance{PlantCode: "P100", From: day, To: day}}),
			[]string{"No supplier delivered this material to the plant in the window"}, []string{"All suppliers", "Lead time against plan"}},
		"delivery to choose": {deliveryPage(DeliveryPage{Hint: i18n.SpendDeliveryChoose}), []string{"Choose a plant and enter a material"}, []string{`id="delivery-plant"`}},
		"delivery invalid":   {deliveryPage(DeliveryPage{Invalid: true}), []string{"A filter in the address is not valid."}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markupOf(t, ctx, tc.view)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q, want it in the markup", want)
				}
			}
			for _, lack := range tc.lacks {
				if strings.Contains(got, lack) {
					t.Errorf("got %q in the markup, want none", lack)
				}
			}
		})
	}
}

// TestSpendFor: an address of the lane leaves an empty filter out.
func TestSpendFor(t *testing.T) {
	if got := SpendFor(SpendPath, url.Values{FieldYear: {"2026"}, FieldCompany: {""}}); got != "/purchasing/spend?fiscal_year=2026" {
		t.Errorf("got %q, want /purchasing/spend?fiscal_year=2026", got)
	}
}
