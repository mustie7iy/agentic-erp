package ui

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// cashComponents are the lane cash's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func cashComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"Cash":               Cash(signedIn(), cashPosition(true)),
		"cash plain":         cashPage(cashPosition(false)),
		"cash no company":    cashPage(CashPage{CashState: CashState{NoCompany: true}}),
		"cash invalid":       cashPage(CashPage{Companies: []Option{}, CashState: CashState{Invalid: true}}),
		"cash refused":       cashPage(CashPage{CashState: CashState{Refusal: &r}}),
		"CashForecast":       CashForecast(signedIn(), forecast(true)),
		"forecast plain":     forecastPage(forecast(false)),
		"forecast empty":     forecastPage(ForecastPage{Forecast: &Forecast{ReadDate: day, TimeZone: "UTC"}}),
		"forecast overdrawn": forecastPage(overdrawn()),
		"forecast no flows":  forecastPage(ForecastPage{Forecast: &Forecast{ReadDate: day, TimeZone: "UTC", Currencies: []ForecastCurrency{{Currency: "AED"}}}}),
		"forecast to error":  forecastPage(ForecastPage{Filters: ForecastFilters{Grain: "week", To: "x", ToError: i18n.FilterDateInvalid}}),
		"CashFlows":          CashFlows(signedIn(), forecastFlows(true)),
		"flows plain":        cashFlowsPage(forecastFlows(false)),
		"flows to choose":    cashFlowsPage(ForecastFlowsPage{Forecast: CashForecastPath}),
		"flows refused":      cashFlowsPage(ForecastFlowsPage{CashState: CashState{Refusal: &r}}),
		"flows none":         cashFlowsPage(ForecastFlowsPage{Flows: &ForecastFlowList{ReadDate: day}}),
	}
	maps.Copy(out, liquidityComponents())
	return out
}

// markupOf is the component's markup.
func markupOf(t *testing.T, ctx context.Context, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(ctx, &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	return out.String()
}

// aed is an amount in dirhams.
func aed(amount string) Money { return Money{Amount: amount, Currency: "AED"} }

// cashPosition is the position's page: two currencies with a converted
// total that leaves one out, and banks in every state; or one currency
// and a bank without a day.
func cashPosition(full bool) CashPage {
	days := []CashDay{{Date: day, Opening: aed("1000.00"), Closing: aed("-250.50"), Available: aed("4749.50"), Flows: []CashFlow{
		{Source: Label{Key: i18n.CashSourcePayable}, Certainty: Label{Key: i18n.CashCertaintyExpected}, Count: 2, Amount: aed("-1250.50")},
		{Source: Label{Raw: "lottery"}, Certainty: Label{Raw: "hoped"}, Late: true, Count: 1, Amount: aed("0.00")}}}}
	if !full {
		return CashPage{Days: 14, Tabs: CashTabs{Position: CashPath}, Position: &CashPosition{ReadDate: day, TimeZone: "UTC",
			Currencies: []CashCurrency{{Currency: "AED"}}, Banks: []CashBank{{Code: "MAIN", Account: Masked("4321"), Currency: "AED", Opening: aed("0.00")}}}}
	}
	closing, line := aed("-250.50"), aed("5000.00")
	return CashPage{Days: 7, Tabs: CashTabs{Position: CashPath + "?legal_entity_id=c1", Forecast: CashForecastPath + "?legal_entity_id=c1"},
		Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}},
		Position: &CashPosition{ReadDate: day, TimeZone: "Asia/Dubai",
			Currencies: []CashCurrency{{Currency: "AED", Days: days}, {Currency: "USD", Days: []CashDay{{Date: day, Opening: Money{"5.00", "USD"},
				Closing: Money{"5.00", "USD"}, Available: Money{"5.00", "USD"}}}}},
			Converted: &CashConverted{Day: day, Closing: aed("-232.14"), Incomplete: []string{"USD", "JPY"}},
			Banks: []CashBank{
				{Code: "MAIN", Account: Masked("4321"), Currency: "AED", BIC: "EBILAEAD", StatementDate: day, Opening: aed("1000.00"), Closing: &closing,
					Available: &closing, CreditLine: &line},
				{Code: "OLD", Account: Masked("0001"), Currency: "USD", Stale: true, Gap: true, Inactive: true, Opening: Money{"5.00", "USD"}}}}}
}

// forecast is the forecast's page: a currency whose balance goes below
// zero, with blocked items counted, an unclassified row and orders dated
// by a fallback; or a plain one.
func forecast(full bool) ForecastPage {
	periods := []ForecastPeriod{
		{Start: day, End: day, Grain: Label{Key: i18n.CashGrainDay}, Net: aed("-1250.50"), Closing: aed("-250.50"), Flows: CashFlowsPath + "?currency=AED&from=2026-10-22"},
		{Start: day.AddDate(0, 0, 1), Grain: Label{Raw: "fortnight"}, Net: aed("900.00"), Closing: aed("649.50"), Flows: CashFlowsPath + "?currency=AED"}}
	c := ForecastCurrency{Currency: "AED", Opening: aed("1000.00"), Banks: 1, Total: aed("-350.50"), Beyond: aed("0.00"), Periods: periods,
		Items: []ForecastItem{{Code: "OPS", Name: "Operating", Total: aed("-350.50"), Beyond: aed("0.00"), Flows: CashFlowsPath + "?liquidity_item=OPS"}}}
	if !full {
		return ForecastPage{Tabs: CashTabs{Forecast: CashForecastPath}, Forecast: &Forecast{ReadDate: day, TimeZone: "UTC", Currencies: []ForecastCurrency{c}}}
	}
	stale, gap := c, c
	stale.Currency, stale.Stale = "USD", true
	gap.Currency, gap.Gap, gap.Stale = "EUR", true, true
	gap.Items = append(gap.Items, ForecastItem{Level: 1, Total: aed("0.00"), Beyond: aed("12.00"), Flows: CashFlowsPath + "?unclassified=true"})
	gap.BlockedPayables = ForecastBlocked{Amount: aed("-75.00"), Count: 3}
	return ForecastPage{Tabs: CashTabs{Position: CashPath, Forecast: CashForecastPath},
		Filters:  ForecastFilters{Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}}, Grain: "week", To: "2027-01-31", Certainty: "expected", Blocked: true},
		Forecast: &Forecast{ReadDate: day, TimeZone: "Asia/Dubai", Blocked: true, TermExceptions: 2, Currencies: []ForecastCurrency{c, stale, gap}}}
}

// overdrawn is a forecast that opens and ends below zero, with flows in
// that no rule classifies and a lower item's (which its top item counts).
func overdrawn() ForecastPage {
	return ForecastPage{Forecast: &Forecast{ReadDate: day, Currencies: []ForecastCurrency{{Currency: "AED", Opening: aed("-100.00"),
		Items:   []ForecastItem{{Total: aed("50.00")}, {Code: "X", Level: 1, Total: aed("9.00")}, {Code: "Z", Total: aed("0.40")}},
		Periods: []ForecastPeriod{{Start: day, Closing: aed("-50.00")}}}}}}
}

// crowded is a forecast of ten top items, more than a Sankey draws one
// by one: the six largest without their sign are drawn, the others in
// and out are one node each, an item at zero in neither.
func crowded() ForecastPage {
	var items []ForecastItem
	for i, amount := range []string{"300.00", "900.00", "-200.00", "800.00", "700.00", "0.00", "600.00", "500.00", "-400.00", "100.00", "-50.00"} {
		items = append(items, ForecastItem{Code: fmt.Sprintf("I%d", i), Name: "Item", Total: aed(amount)})
	}
	return ForecastPage{Forecast: &Forecast{ReadDate: day, Currencies: []ForecastCurrency{{Currency: "AED", Opening: aed("1000.00"), Items: items,
		Periods: []ForecastPeriod{{Start: day, Closing: aed("2000.00")}}}}}}
}

// forecastFlows is the flows' page: flows of every kind with a next
// page; or one plain flow.
func forecastFlows(full bool) ForecastFlowsPage {
	plain := ForecastFlowRow{Date: day, Source: Label{Key: i18n.CashSourcePayable}, Certainty: Label{Key: i18n.CashCertaintyExpected}, Counted: true,
		Amount: aed("-119.00"), Share: aed("-119.00")}
	if !full {
		return ForecastFlowsPage{Forecast: CashForecastPath, Flows: &ForecastFlowList{ReadDate: day, TimeZone: "UTC", Total: aed("-119.00"), Count: 1,
			Rows: []ForecastFlowRow{plain}}}
	}
	blocked := plain
	blocked.Source, blocked.Late, blocked.Counted, blocked.Partner = Label{Raw: "lottery"}, true, false, "100482 Gulf Star Retail"
	blocked.Documents = []ForecastFlowDocument{{Kind: Label{Key: i18n.CashDocJournalEntry}, Number: "1900000001"}, {Kind: Label{Raw: "voucher"}}}
	blocked.Further = 3
	more := plain
	more.Further = 1
	return ForecastFlowsPage{Forecast: CashForecastPath + "?legal_entity_id=c1",
		Filters: ForecastFlowFilters{CashLists: cashLists(), Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}}, Currency: "aed", From: "x", To: "y", Item: "OPS",
			Unclassified: true, Certainty: "planned", Blocked: true, CurrencyError: i18n.CashCurrencyInvalid, FromError: i18n.FilterDateInvalid,
			ToError: i18n.FilterDateInvalid},
		Flows: &ForecastFlowList{ReadDate: day, TimeZone: "Asia/Dubai", Total: aed("-238.00"), Count: 51, Rows: []ForecastFlowRow{plain, blocked, more},
			More: CashFlowsPath + "?page=p2"}}
}

// TestCashScreens: the cash position names each currency's balance in a
// tile of its own with its exact amount, each bank's state in words and
// the movements expected; the forecast draws each currency's balance by
// period with the amounts as the API wrote them and links a period and
// an item to their flows; the flows say what is not counted and total
// what the API totals.
func TestCashScreens(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		view  templ.Component
		wants []string
	}{
		"position": {cashPage(cashPosition(true)), []string{`title="-250.50 AED"`, "-250.50", `title="5.00 USD"`, "Every currency, converted",
			"Without USD, JPY: no exchange rate", "at the end of 2026-10-22", "Statement out of date", "Statement missing", "Inactive", "Up to date",
			"EBILAEAD", "•••• 4321", "AED by day", "Expected movements in USD", "Supplier open items", "lottery", "hoped", "Late",
			"No movement is expected in these days.", `href="/cash/forecast?legal_entity_id=c1"`, `aria-current="page"`, "7 days", "Asia/Dubai"}},
		"position alone": {cashPage(cashPosition(false)), []string{"House bank accounts", "MAIN", "Up to date"}},
		"no company":     {cashPage(CashPage{CashState: CashState{NoCompany: true}}), []string{"No company to show"}},
		"forecast": {forecastPage(forecast(true)), []string{"Balance at period end in AED", `aria-label="2026-10-22: Balance (250.50) AED"`, `class="c-neg"`,
			"2 sales orders name a payment term that is not configured.", "of 1 house bank account", "Statement out of date", "Statement missing",
			"Counted in the totals", "3 flows", `href="/cash/forecast/flows?currency=AED&amp;from=2026-10-22"`, `href="/cash/forecast/flows?liquidity_item=OPS"`,
			"Not classified", "fortnight", "EUR by liquidity item", "USD by period", "Operating", "Where the cash comes from and goes in AED",
			`aria-label="Opening balance → Flows in the periods: 1,000.00 AED"`, `aria-label="Flows in the periods → OPS Operating: (350.50) AED"`,
			`aria-label="Flows in the periods → Closing balance: 649.50 AED"`}},
		"forecast overdrawn": {forecastPage(overdrawn()), []string{`aria-label="Flows in the periods → Overdraft at the start: (100.00) AED"`,
			`aria-label="Not classified → Flows in the periods: 50.00 AED"`, `aria-label="Shortfall at the end → Flows in the periods: (50.00) AED"`}},
		"forecast crowded": {forecastPage(crowded()), []string{`aria-label="I1 Item → Flows in the periods: 900.00 AED"`,
			`aria-label="Flows in the periods → I8 Item: (400.00) AED"`, `aria-label="Flows in the periods" data-tip="Flows in the periods">`,
			`aria-label="Other items in (2) → Flows in the periods: Each item and its exact amount are in the items table"`,
			`aria-label="Flows in the periods → Other items out (2): Each item and its exact amount are in the items table"`,
			`aria-label="Other items in (2)" data-tip`}},
		"forecast plain": {forecastPage(forecast(false)), []string{"Not counted", "0 flows"}},
		"forecast empty": {forecastPage(ForecastPage{Forecast: &Forecast{ReadDate: day}}), []string{"No currency has a balance or a flow."}},
		"forecast, a currency without flows": {forecastPage(ForecastPage{Forecast: &Forecast{ReadDate: day, Currencies: []ForecastCurrency{{Currency: "AED",
			Opening: aed("1000.00")}}}}), []string{"No flow falls in a period up to the date chosen", "No flow to classify by liquidity item",
			"The balance stays at its opening amount in this currency."}},
		"flows": {cashFlowsPage(forecastFlows(true)), []string{"51 flows", "100482 Gulf Star Retail", "Journal entry", "1900000001", "voucher", "and 3 more",
			"and 1 more", "Not counted", "Late", "Total of the shares counted", "(238.00)", `href="/cash/forecast/flows?page=p2"`,
			"Enter a currency as three capital letters, for example AED.", `href="/cash/forecast?legal_entity_id=c1"`}},
		"flows to choose": {cashFlowsPage(ForecastFlowsPage{}), []string{"Choose a currency"}},
		"flows none":      {cashFlowsPage(ForecastFlowsPage{Flows: &ForecastFlowList{}}), []string{"No flow in this selection.", "0 flows"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markupOf(t, ctx, tc.view)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got %s, want %q in it", got, want)
				}
			}
		})
	}
	alone := markupOf(t, ctx, cashPage(cashPosition(false)))
	if strings.Contains(alone, `aria-current="page"`) || strings.Contains(alone, "erp-stat-value") {
		t.Errorf("a position alone, without a day: got tabs or a tile in %s", alone)
	}
	if got := markupOf(t, ctx, cashFlowsPage(ForecastFlowsPage{Flows: &ForecastFlowList{}})); strings.Contains(got, "<tfoot") {
		t.Errorf("no flows: got a total row in %s", got)
	}
}

// TestWholeUnits: an amount's whole units are its digits before the
// point, towards zero, never rounded; what is no number is zero.
func TestWholeUnits(t *testing.T) {
	for amount, want := range map[string]int64{"1284330.99": 1284330, "-250.50": -250, "-0.99": 0, "7": 7, "": 0, "x.5": 0,
		"99999999999999999999.00": 9223372036854775807} {
		if got := wholeUnits(amount); got != want {
			t.Errorf("%q: got %d, want %d", amount, got, want)
		}
	}
	if got := CashFor(CashFlowsPath, url.Values{FieldCurrency: {"AED"}, FieldItem: {""}}); got != "/cash/forecast/flows?currency=AED" {
		t.Errorf("address: got %q, want the query without its empty values", got)
	}
	tile := cashTile(ds.M(i18n.CashTileClosing), aed("1284330.99"), ds.Msg{}, 4)
	if tile.Value.Text != "1284330.99" || tile.Exact != "1284330.99 AED" || tile.Unit.Text != "AED" {
		t.Errorf("tile: got %+v, want the exact amount in AED", tile)
	}
	if below := cashTile(ds.M(i18n.CashTileOpening), aed("-0.75"), ds.Msg{}, 4); below.Value.Text != "-0.75" {
		t.Errorf("a balance below zero: got %q, want -0.75 with its sign", below.Value.Text)
	}
}
