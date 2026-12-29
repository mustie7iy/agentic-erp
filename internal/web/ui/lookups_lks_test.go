package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the fields that waited for a kind (lane lks): each
// form and filter drawn with its lists, as a person who reads them sees
// it. consolidationComponents takes them in, so the guard of typed
// fields (TestFixedFieldsArePickLists) sees every field picked.

// lksPicked are the lane's forms and filters with the lists l gives
// each kind: read (listedOf, with the kind's sample entries) or not the
// person's to read (unreadOf).
func lksPicked(l func(kind string, entries ...ds.Entry) Lookup) map[string]templ.Component {
	group := GroupPicks{Years: l(LookupGroupYear, pickYears.Entries...), Periods: l(LookupGroupPeriod, ds.Entry{Code: "11"}, ds.Entry{Code: "12"})}
	keys := l(LookupItemKey)
	metrics := l(LookupMetric, ds.Entry{Code: "revenue", Name: "Revenue"}, ds.Entry{Code: "spend", Name: "Spend"})

	runs := consolList(true)
	runs.Filters.Period, runs.Filters.PeriodError, runs.Filters.Picks, runs.Start.Picks = "11", "", group, group
	sheet := ConsolSheetFilters{Groups: []Option{{Value: "ACME", Text: "ACME Acme group", Selected: true}}, Year: "2026", Years: group.Years}
	balances := consolBalancesView()
	balances.Accounts = l(LookupGroupAccount)

	ranges := numberingRangeList()
	ranges.Types = l(LookupNumberRangeType, ds.Entry{Code: "journal_sa", Name: "journal_sa"}, ds.Entry{Code: "supplier_invoice", Name: "supplier_invoice"})
	history := deprRunSheetOf(true).Filters
	history.Class, history.Classes = "MACH", l(LookupAssetClass, ds.Entry{Code: "MACH", Name: "Machinery"}, ds.Entry{Code: "VEH", Name: "Vehicles"})
	user := userFormOf(false, true)
	user.Values[FieldUserModel] = "erp-default"
	user.Models = l(LookupModelAlias, ds.Entry{Code: "erp-close", Name: "erp-close"}, ds.Entry{Code: "erp-default", Name: "erp-default"})

	watchers, watcher, query, forecast := metricListOf(true), metricFormOf(false), exploreQueryOf(false), exploreForecastOf(false)
	watchers.Metric, watchers.Metrics = "spend", metrics
	watcher.MetricList = metrics
	query.Metric, query.Choices = "spend", ExploreChoices{MetricList: metrics}
	forecast.Metric, forecast.Choices = "revenue", ExploreChoices{MetricList: metrics}

	material := materialFormNew(false)
	material.Picks.Languages = l(LookupLanguageTag)

	margin := coReportFilters("")
	margin.ItemKeys, margin.ItemKey, margin.Picks.ItemKeys = true, "BRACKET-M8", keys
	prices := salesPriceListOf()
	prices.Companies, prices.Keys = []Option{{Value: "c1", Text: "Acme"}}, keys
	contract, order, quotation, revision, rfq := contractFormOf(true), orderEntryOf2(false), quotationForm(false), quotationForm(true), rfqFormOf(true)
	contract.Picks.Keys, order.Picks.Keys, quotation.Picks.Keys, revision.Picks.Keys, rfq.Picks.Keys = keys, keys, keys, keys, keys
	revision.Company = "c1"

	return map[string]templ.Component{
		"consolidation runs": consolFilters(runs.Filters), "consolidation start": consolStartForm(*runs.Start), "group sheet": consolSheetBar(sheet),
		"group balances": consolBalanceFilters(consolHeaderView(true), balances), "number ranges": numberingRangeFilters(ranges),
		"history sheet": deprRunSheetBar(history), "user": userFormPage(user), "watchers": metricWatchersPage(watchers),
		"watcher": metricWatcherFormPage(watcher), "explorer": exploreBar(query), "forecast": exploreForecastBar(forecast),
		"material": materialFormPage(material), "margin": coReportFilterBar(margin), "prices": salesPriceFilters(prices),
		"contract": contractFormPage(contract), "order": orderEntryPage(order), "quotation": quotationFormPage(quotation),
		"revision": quotationFormPage(revision), "rfq": rfqFormPage(rfq),
	}
}

// lksPickComponents are the lane's forms and filters with their lists
// read, for the guard.
func lksPickComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for name, c := range lksPicked(listedOf) {
		out["lks picked "+name] = c
	}
	return out
}

// lksUnread is a kind's list for a person who may not read it.
func lksUnread(kind string, _ ...ds.Entry) Lookup { return unreadOf(kind) }

// lksDropDowns are the lane's fields that choose from a drop-down, by
// page and control id, each with the option its sample holds chosen.
var lksDropDowns = map[string]map[string]string{
	"consolidation runs":  {"filter-year": `<option selected value="2026">`, "filter-period": `<option selected value="11">11</option>`},
	"consolidation start": {"start-year": `<option selected value="2026">`, "start-period": `<option selected value="11">11</option>`},
	"group sheet":         {"consol-sheet-year": `<option selected value="2026">`},
	"number ranges":       {"ranges-type": `<option selected value="supplier_invoice">supplier_invoice</option>`},
	"history sheet":       {"deprrun-sheet-class": `<option selected value="MACH">MACH Machinery</option>`},
	"user":                {"user-model": `<option selected value="erp-default">erp-default</option>`},
	"watchers":            {"metric-metric": `<option selected value="spend">spend Spend</option>`},
	"watcher":             {"metric-metric": `<option selected value="spend">spend Spend</option>`},
	"explorer":            {"explore-metric": `<option selected value="spend">spend Spend</option>`},
	"forecast":            {"forecast-metric": `<option selected value="revenue">revenue Revenue</option>`},
}

// lksSearches are the lane's fields that search a list, by page and
// control id, each with the lookup it asks and the company it asks it
// with: the selector of the form's company field, or the id of the
// document's own company in the lookup's address ("" twice: the
// tenant's list).
var lksSearches = map[string]map[string][2]string{
	"group balances": {"balances-account": {"/lookups/group-account", ""}},
	"material":       {"materialform-language": {"/lookups/language-tag", ""}, "line-1-text_language": {"/lookups/language-tag", ""}},
	"margin":         {"co-itemkey": {"/lookups/item-key", `hx-include="#co-company"`}},
	"prices":         {"prices-key": {"/lookups/item-key", `hx-include="#prices-company"`}},
	"contract":       {"contract-item-1-item_key": {"/lookups/item-key", `hx-include="#contract-company"`}},
	"order":          {"line-1-item_key": {"/lookups/item-key", `hx-include="#orderentry-company"`}},
	"quotation":      {"quotation-line-1-item_key": {"/lookups/item-key", `hx-include="#quotation-company"`}},
	"revision":       {"quotation-line-1-item_key": {"/lookups/item-key?legal_entity_id=c1", ""}},
	"rfq":            {"rfq-item_key-1": {"/lookups/item-key", `hx-include="#rfq-company"`}},
}

// lksFilters are the pages that are filter bars: a person who may not
// read a list keeps the bar's field as it was, without the words that
// say so; a form says them.
var lksFilters = map[string]bool{"consolidation runs": true, "group sheet": true, "group balances": true, "number ranges": true, "history sheet": true,
	"watchers": true, "explorer": true, "forecast": true, "margin": true, "prices": true}

// TestLksPicks: every field of the lane is a pick list for a person who
// reads its list: a drop-down with the value held chosen, or a search of
// its lookup with the form's company; the start form's year is asked
// for again with the group chosen.
func TestLksPicks(t *testing.T) {
	t.Parallel()
	pages := lksPicked(listedOf)
	for page, fields := range lksDropDowns {
		got := markup(t, pages[page])
		for id, chosen := range fields {
			if tag := field(t, got, id); !strings.HasPrefix(tag, "<select") || !strings.Contains(tag, ds.PickAttr+`="`+ds.PickList+`"`) {
				t.Errorf("%s, %s: got %s, want a drop-down", page, id, tag)
			}
			if !strings.Contains(got, chosen) {
				t.Errorf("%s, %s: got no %s, want the value held chosen", page, id, chosen)
			}
		}
	}
	for page, fields := range lksSearches {
		got := markup(t, pages[page])
		for id, want := range fields {
			tag := field(t, got, id)
			if !strings.Contains(tag, ds.PickAttr+`="`+ds.PickSearch+`"`) || !strings.Contains(tag, `hx-get="`+want[0]+`"`) || !strings.Contains(tag, want[1]) {
				t.Errorf("%s, %s: got %s, want a search of %s with %s", page, id, tag, want[0], want[1])
			}
		}
	}
	start := field(t, markup(t, pages["consolidation start"]), "start-year")
	if !strings.Contains(start, `hx-get="/lookups/group-fiscal-year"`) || !strings.Contains(start, `hx-include="#start-group"`) {
		t.Errorf("the start form's year: got %s, want it asked for again with the group", start)
	}
}

// TestLksTyped: a person who may not read a list keeps the field typed:
// a form's says so, a filter bar's is the plain field it was.
func TestLksTyped(t *testing.T) {
	t.Parallel()
	pages := lksPicked(lksUnread)
	ids := map[string][]string{}
	for page, fields := range lksDropDowns {
		for id := range fields {
			ids[page] = append(ids[page], id)
		}
	}
	for page, fields := range lksSearches {
		for id := range fields {
			ids[page] = append(ids[page], id)
		}
	}
	for page, fields := range ids {
		got := markup(t, pages[page])
		for _, id := range fields {
			tag := field(t, got, id)
			typed := strings.Contains(tag, ds.PickAttr+`="`+ds.PickTyped+`"`)
			switch {
			case !strings.HasPrefix(tag, "<input"):
				t.Errorf("%s, %s: got %s, want a typed field", page, id, tag)
			case lksFilters[page] && strings.Contains(tag, ds.PickAttr):
				t.Errorf("%s, %s: got %s, want the bar's plain field", page, id, tag)
			case !lksFilters[page] && !typed:
				t.Errorf("%s, %s: got %s, want the typed field that says so", page, id, tag)
			}
		}
	}
}

// TestMetricModelKept: where the analytics model was read its own choice
// of metrics stays, whatever the pick list holds.
func TestMetricModelKept(t *testing.T) {
	t.Parallel()
	f := metricFormOf(true)
	f.MetricList = listedOf(LookupMetric, ds.Entry{Code: "other", Name: "Other"})
	got := markup(t, metricWatcherFormPage(f))
	if tag := field(t, got, "metric-metric"); strings.Contains(tag, ds.PickAttr) || !strings.Contains(got, `value="spend"`) || strings.Contains(got, `value="other"`) {
		t.Errorf("the metric with the model read: got %s, want the model's own choice", tag)
	}
}
