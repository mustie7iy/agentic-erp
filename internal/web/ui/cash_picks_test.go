package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// cashLists are the cash screens' pick lists as read: three currencies
// and two liquidity items.
func cashLists() CashLists {
	return CashLists{
		Currencies: Lookup{Kind: LookupCurrency, Listed: true, Entries: []ds.Entry{{Code: "AED", Name: "UAE Dirham"}, {Code: "CAD", Name: "Canadian Dollar"},
			{Code: "USD", Name: "US Dollar"}}},
		Items: Lookup{Kind: LookupLiquidityItem, Listed: true, Entries: []ds.Entry{{Code: "OPS", Name: "Operations"}, {Code: "TAX", Name: "Taxes"}}}}
}

// drawn is the component's markup.
func drawn(t *testing.T, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// wantControls checks each control of the page, by its id, for what its
// markup must hold.
func wantControls(t *testing.T, name, page string, wants map[string][]string) {
	t.Helper()
	for id, parts := range wants {
		got := field(t, page, id)
		for _, want := range parts {
			if !strings.Contains(got, want) {
				t.Errorf("%s, %s: got %s, want %s in it", name, id, got, want)
			}
		}
	}
}

// TestCashFieldsArePickLists: the currency and the liquidity item of the
// cash screens' filters and of the memo record's form are drop-downs of
// the lists read (product owner 2026-12-27, ADR-0087). A filter that
// narrows by a list keeps every entry as its empty choice; a currency
// that must be named has the drop-down's own; the value held is chosen,
// and one the list does not hold stays an option, as sent. A person who
// may not read the lists types the codes, each field saying so, and the
// hint on how a currency is typed is shown with the typed field alone.
func TestCashFieldsArePickLists(t *testing.T) {
	t.Parallel()
	lists := cashLists()
	pages := map[string]func(CashLists) templ.Component{
		"lines": func(l CashLists) templ.Component {
			return actualLinesPage(ActualLinesPage{Filters: ActualLinesFilters{CashLists: l, Currency: "AED", Item: "TAX"}})
		},
		"flows": func(l CashLists) templ.Component {
			return cashFlowsPage(ForecastFlowsPage{Filters: ForecastFlowFilters{CashLists: l, Currency: "AED", Item: "TAX"}})
		},
		"snapflows": func(l CashLists) templ.Component {
			return snapshotFlowsPage(SnapshotFlowsPage{Action: "/s/flows", Filters: SnapshotFlowFilters{CashLists: l, Currency: "AED", Item: "TAX"}})
		},
		"vdocs": func(l CashLists) templ.Component {
			return lvDocsPage(VarianceDocsPage{Filters: VarianceDocFilters{CashLists: l, Currency: "AED", Item: "TAX"}})
		},
	}
	const hint = "Three capital letters, for example AED."
	for name, page := range pages {
		got := drawn(t, page(lists))
		wantControls(t, name, got, map[string][]string{
			name + "-currency": {`<select`, `data-erp-pick="list"`, `name="currency"`},
			name + "-item":     {`<select`, `data-erp-pick="list"`, `name="liquidity_item"`},
		})
		for _, want := range []string{`<option selected value="AED">AED UAE Dirham</option>`, `<option value="USD">USD US Dollar</option>`,
			`<option selected value="TAX">TAX Taxes</option>`, `<option value="">Every liquidity item</option>`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: got no %s in the filters", name, want)
			}
		}
		if strings.Contains(got, hint) {
			t.Errorf("%s: got the hint on how a currency is typed under a drop-down, want none", name)
		}
		typed := drawn(t, page(CashLists{Currencies: Lookup{Kind: LookupCurrency, Listed: true, Unread: true},
			Items: Lookup{Kind: LookupLiquidityItem, Listed: true, Unread: true}}))
		wantControls(t, name+" not readable", typed, map[string][]string{
			name + "-currency": {`<input`, `type="text"`, `value="AED"`},
			name + "-item":     {`<input`, `type="text"`, `value="TAX"`},
		})
		// A filter bar's field stays as it was, without the hint, which
		// breaks the bar's line (TestFilterBarsInTheBrowser).
		if strings.Contains(typed, ds.PickAttr) || strings.Contains(typed, "-unread") {
			t.Errorf("%s not readable: got a pick or its hint in the bar, want the plain fields", name)
		}
		if !strings.Contains(typed, hint) {
			t.Errorf("%s not readable: got no hint on how a currency is typed", name)
		}
	}
	if got := drawn(t, pages["vdocs"](lists)); !strings.Contains(got, `<option value="">Every currency</option>`) {
		t.Error("the variance's documents: got no choice of every currency, want one: the currency narrows there")
	}
	if got := drawn(t, pages["flows"](lists)); !strings.Contains(got, `<option value="">Choose</option>`) || strings.Contains(got, "Every currency") {
		t.Error("the flows: got no empty choice of a currency that must be named, or a choice of every currency")
	}
	gone := drawn(t, snapshotFlowsPage(SnapshotFlowsPage{Action: "/s/flows", Filters: SnapshotFlowFilters{CashLists: lists, Currency: "XXX", Item: "OLD"}}))
	for _, want := range []string{`<option selected value="XXX">XXX</option>`, `<option selected value="OLD">OLD</option>`} {
		if !strings.Contains(gone, want) {
			t.Errorf("a value the list does not hold: got no %s, want it kept as sent", want)
		}
	}
}

// TestMemoFormPicks: the memo record's form names its currency and its
// liquidity item from drop-downs, both required, what was sent chosen;
// without the lists both are typed as before.
func TestMemoFormPicks(t *testing.T) {
	t.Parallel()
	f := MemoForm{CashLists: cashLists(), Action: "/n", Back: "/m", Values: map[string]string{FieldCurrency: "CAD", FieldItem: "OPS"}}
	page := drawn(t, memoFormPage(f))
	wantControls(t, "the form", page, map[string][]string{
		"memo-currency": {`<select`, `data-erp-pick="list"`, `name="currency"`, `aria-required="true"`},
		"memo-item":     {`<select`, `data-erp-pick="list"`, `name="liquidity_item"`, `aria-required="true"`},
	})
	for _, want := range []string{`<option selected value="CAD">CAD Canadian Dollar</option>`, `<option selected value="OPS">OPS Operations</option>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form: got no %s", want)
		}
	}
	f.CashLists = CashLists{}
	wantControls(t, "no lists", drawn(t, memoFormPage(f)), map[string][]string{
		"memo-currency": {`<input`, `value="CAD"`},
		"memo-item":     {`<input`, `value="OPS"`},
	})
}
