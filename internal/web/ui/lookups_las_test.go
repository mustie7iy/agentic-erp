package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the assets', the leases', the revenue recognition's
// and the analytics' screens (lookup roll-out, wave 3, lane las): each
// form and filter drawn with its lists, as a person who reads them sees
// it. assetPostComponents takes them in, so the guard of typed fields
// (TestFixedFieldsArePickLists) sees every field picked.

// lasPicked are the lane's forms and filters with the lists l gives
// each kind: read (listedOf, with the kind's sample entries) or not
// the person's to read (unreadOf).
func lasPicked(l func(kind string, entries ...ds.Entry) Lookup) map[string]templ.Component {
	years := l(LookupFiscalYear, pickYears.Entries...)
	fiscal := FiscalPicks{Years: years, Periods: l(LookupFiscalPeriod, pickPeriods.Entries...)}
	currencies := l(LookupCurrency, pickCurrencies.Entries...)
	companies := []Option{{Value: "c1", Text: "Acme", Selected: true}}

	acq, offset := assetPostAcqFormOf(true), assetPostAcqFormOf(false)
	acq.Picks = AssetPostPicks{Assets: l(LookupFixedAsset), Accounts: l(LookupAccount), Currencies: currencies}
	offset.Picks = AssetPostPicks{Assets: l(LookupFixedAsset), Accounts: l(LookupAccount), Currencies: currencies, Company: "c1"}
	imp := assetPostImpFormOf(false)
	imp.Currencies, imp.Values[FieldCurrency] = currencies, "CAD"
	clearing := assetPostClearingOf()
	clearing.Companies, clearing.Year, clearing.Years = companies, "2026", years

	move, choose := assetRetFormOf(true, false), assetRetChooserOf(false)
	move.Picks = AssetRetPicks{CostCenters: l(LookupCostCenter), ProfitCenters: l(LookupProfitCenter), Assets: l(LookupFixedAsset), Company: "c1"}
	choose.Assets = l(LookupFixedAsset)

	run := deprRunFormOf(true)
	run.Picks = fiscal
	runs, sheet, expenses := deprRunListOf(true), deprRunSheetOf(true), deprRunExpensesOf(true)
	runs.Filters.Year, runs.Filters.Years = "2026", years
	sheet.Filters.Year, sheet.Filters.Years = "2026", years
	expenses.Filters.Year, expenses.Filters.Years = "2026", years

	assets, created, changed := fixedAssetListOf(true), fixedAssetNewOf(false), fixedAssetChangeOf(false)
	assets.Assets = l(LookupFixedAsset)
	created.Centers, created.Profits = l(LookupCostCenter), l(LookupProfitCenter)
	changed.Fiscal = fiscal
	changed.Values[FixedAssetLineField(FieldFixedAssetFromYear, 1)], changed.Values[FixedAssetLineField(FieldFixedAssetFromPeriod, 1)] = "2026", "2"
	schedule, moves := fixedAssetPageOf(FixedAssetViewSchedule), fixedAssetPageOf(FixedAssetViewMovements)
	schedule.Year, schedule.Years, moves.Year, moves.Years = "2026", years, "", years

	leases, lease, correction := leaseListOf(true), leaseFormOf(false, false), leaseFormOf(true, true)
	leases.Lessors = l(LookupSupplier)
	lease.Lessors, lease.Centers = l(LookupSupplier), l(LookupCostCenter)
	correction.Lessors, correction.Centers, correction.Company = l(LookupSupplier), l(LookupCostCenter), "c1"
	leaseRun := LeaseRunForm{CSRF: "c", Key: "k", Companies: companies, Company: "c1", Year: "2026", Period: "2", Picks: fiscal}

	revenue := revRecRunFormOf(false)
	revenue.Period, revenue.Picks = "3", fiscal

	watcher, query := metricFormOf(true), exploreQueryOf(true)
	watcher.Plans, watcher.Currencies = l(LookupPlanVersion, ds.Entry{Code: "PLAN", Name: "Annual plan"}, ds.Entry{Code: "FC1", Name: "Forecast"}), currencies
	watcher.Values[FieldMetricPlan], watcher.Values[FieldMetricCurrency] = "PLAN", "EUR"
	query.Years = years

	return map[string]templ.Component{
		"acquisition": assetPostAcqForm(acq), "offset": assetPostAcqForm(offset), "impairment": AssetPostImpFormPage(signedIn(), imp),
		"clearing": assetPostClearingFilters(clearing), "transfer": assetRetFormPage(move), "chooser": assetRetChooserPage(choose),
		"depreciation run": deprRunAskForm(run), "depreciation runs": deprRunsPage(runs), "sheet": deprRunSheetBar(sheet.Filters),
		"order expenses": deprRunExpensesPage(expenses), "assets": fixedAssetFilters(assets), "new asset": newFixedAssetPage(created),
		"asset change": changeFixedAssetPage(changed), "schedule": fixedAssetViewForm(schedule), "movements": fixedAssetViewForm(moves),
		"leases": leaseFilters(leases), "lease": leaseFormPage(lease), "lease correction": leaseFormPage(correction),
		"lease run": leaseRunFormPage(leaseRun), "revenue run": revRecRunFormPage(revenue), "watcher": metricWatcherFormPage(watcher),
		"explorer": exploreBar(query),
	}
}

// lasPickComponents are the lane's forms and filters with their lists
// read, for the guard.
func lasPickComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for name, c := range lasPicked(listedOf) {
		out["las picked "+name] = c
	}
	return out
}

// lasUnread is a kind's list for a person who may not read it.
func lasUnread(kind string, _ ...ds.Entry) Lookup { return unreadOf(kind) }

// lasDropDowns are the lane's fields that choose from a drop-down, by
// page and control id, each with the option its sample holds chosen.
var lasDropDowns = map[string]map[string]string{
	"offset":            {"assetpost-acq-currency": `<option selected value="CAD">CAD Canadian Dollar</option>`},
	"impairment":        {"assetpost-imp-currency": `<option selected value="CAD">CAD Canadian Dollar</option>`},
	"clearing":          {"assetpost-clearing-year": `<option selected value="2026">`},
	"depreciation run":  {"deprrun-new-year": `<option selected value="2026">`, "deprrun-new-period": `<option selected value="1">1</option>`},
	"depreciation runs": {"deprrun-year": `<option selected value="2026">`},
	"sheet":             {"deprrun-sheet-year": `<option selected value="2026">`},
	"order expenses":    {"deprrun-exp-year": `<option selected value="2026">`},
	"asset change": {"fixedasset-from-year-1": `<option selected value="2026">`, "fixedasset-from-period-1": `<option selected value="2">2</option>`,
		"fixedasset-from-year-2": `<option selected value="">None</option>`, "fixedasset-from-period-2": `<option selected value="">None</option>`},
	"schedule":    {"fixedasset-year": `<option selected value="2026">`},
	"movements":   {"fixedasset-year": `<option selected value="">All</option>`},
	"lease run":   {"lease-run-year": `<option selected value="2026">`, "lease-run-period": `<option selected value="2">2</option>`},
	"revenue run": {"revrec-run-year": `<option selected value="2026">`, "revrec-run-period": `<option selected value="3">3</option>`},
	"watcher": {"metric-plan": `<option selected value="PLAN">PLAN Annual plan</option>`,
		"metric-currency": `<option selected value="EUR">EUR Euro</option>`},
	"explorer": {"explore-year": `<option selected value="2026">`},
}

// lasSearches are the lane's fields that search a list, by page and
// control id, each with the lookup it asks and the company it asks it
// with: the selector of the form's company field, or the id of the
// document's own company in the lookup's address.
var lasSearches = map[string]map[string][2]string{
	"acquisition": {"assetpost-acq-asset": {"/lookups/fixed-asset", `hx-include="#assetpost-acq-company"`}},
	"offset":      {"assetpost-acq-offset": {"/lookups/account?legal_entity_id=c1", ""}},
	"transfer": {"assetret-cost-center": {"/lookups/cost-center?legal_entity_id=c1", ""},
		"assetret-profit-center": {"/lookups/profit-center?legal_entity_id=c1", ""},
		"assetret-receiver":      {"/lookups/fixed-asset?legal_entity_id=c1", ""}},
	"chooser": {"assetret-choose-number": {"/lookups/fixed-asset", `hx-include="#assetret-choose-company"`}},
	"assets":  {"fixedasset-number": {"/lookups/fixed-asset", `hx-include="#fixedasset-company"`}},
	"new asset": {"fixedasset-new-center": {"/lookups/cost-center", `hx-include="#fixedasset-new-company"`},
		"fixedasset-new-profit": {"/lookups/profit-center", `hx-include="#fixedasset-new-company"`}},
	"leases": {"lease-lessor": {"/lookups/supplier", `hx-include="#lease-company"`}},
	"lease": {"lease-lessor": {"/lookups/supplier", `hx-include="#lease-company"`},
		"lease-center": {"/lookups/cost-center", `hx-include="#lease-company"`}},
	"lease correction": {"lease-lessor": {"/lookups/supplier?legal_entity_id=c1", ""},
		"lease-center": {"/lookups/cost-center?legal_entity_id=c1", ""}},
}

// lasFilters are the pages that are filter bars: a person who may not
// read a list keeps the bar's field as it was, without the words that
// say so; a form says them.
var lasFilters = map[string]bool{"clearing": true, "depreciation runs": true, "sheet": true, "order expenses": true, "assets": true, "leases": true,
	"explorer": true}

// TestLasFieldsArePickLists: no code of a known list is typed on the
// assets', the leases', the revenue recognition's and the analytics'
// screens (product owner 2026-12-27, ADR-0087). A currency, a fiscal
// year, a period and a plan category are drop-downs of the lists read,
// what the field holds chosen; an asset, an account, a cost center, a
// profit center and a lessor are searches of the company's list, asked
// with the form's company field or, on a document's own form, with its
// company. A filter's search offers the entries no longer chosen anew
// too; a form's leaves them out.
func TestLasFieldsArePickLists(t *testing.T) {
	t.Parallel()
	pages := lasPicked(listedOf)
	for page, controls := range lasDropDowns {
		got := drawn(t, pages[page])
		for id, chosen := range controls {
			wantControls(t, page, got, map[string][]string{id: {`<select`, `data-erp-pick="list"`}})
			if !strings.Contains(got, chosen) {
				t.Errorf("%s, %s: got no %s, want what the field holds chosen", page, id, chosen)
			}
		}
	}
	for page, controls := range lasSearches {
		got := drawn(t, pages[page])
		for id, asks := range controls {
			wantControls(t, page, got, map[string][]string{id: {`<input`, `data-erp-pick="search"`, `hx-get="` + templ.EscapeString(asks[0]) + `"`, asks[1],
				`list="` + id + `-list"`}})
			form := strings.Contains(field(t, got, id), `&#34;form&#34;:&#34;1&#34;`)
			if form == lasFilters[page] {
				t.Errorf("%s, %s: got a form's search %v, want %v: a filter offers what is no longer chosen anew too", page, id, form, !lasFilters[page])
			}
		}
	}
}

// TestLasFieldsOfAListNotRead: a person who may not read a list types
// the code as before. On a form the field says so; in a filter bar it
// stays the plain field it was, since the words break the bar's line.
func TestLasFieldsOfAListNotRead(t *testing.T) {
	t.Parallel()
	pages := lasPicked(lasUnread)
	ids := map[string][]string{}
	for page, controls := range lasDropDowns {
		for id := range controls {
			ids[page] = append(ids[page], id)
		}
	}
	for page, controls := range lasSearches {
		for id := range controls {
			ids[page] = append(ids[page], id)
		}
	}
	for page, controls := range ids {
		got := drawn(t, pages[page])
		for _, id := range controls {
			tag := field(t, got, id)
			if !strings.HasPrefix(tag, "<input") {
				t.Errorf("%s, %s: got %s, want a typed field", page, id, tag)
			}
			said := strings.Contains(tag, `data-erp-pick="typed"`) && strings.Contains(got, `id="`+id+`-unread"`)
			if said == lasFilters[page] {
				t.Errorf("%s, %s: got the words of a list not read %v, want %v", page, id, said, !lasFilters[page])
			}
		}
	}
}

// TestLasHints: a field that became a picker says nothing of how its
// code is typed. A drop-down of years has no hint; a picker whose hint
// said "its code" says what the field means, or nothing; a hint that
// says which period, plan or currency is meant is kept. A person who
// types keeps the hint that says how.
func TestLasHints(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		page          string
		picked, typed []string
	}{
		"a run's year":        {"revenue run", nil, []string{"As 2026."}},
		"a run's period":      {"revenue run", []string{"A regular posting period, open in every ledger."}, []string{"A regular posting period, open in every ledger."}},
		"a transfer's center": {"transfer", []string{"Only for an asset without a cost center."}, []string{"Its code.", "Its code; only for an asset without a cost center."}},
		"an offset account": {"offset", []string{"A G/L account of the company: no reconciliation account"},
			[]string{"A G/L account of the company by its number"}},
		"a new asset's centers": {"new asset", []string{"A cost center of the company; its depreciation is posted on it.",
			"A profit center, without a cost center"}, []string{"The code of a cost center of the company", "The code of a profit center"}},
		"a lease's lessor": {"lease", []string{"A supplier of the company.", "The cost center the lease&#39;s interest and depreciation are posted on."},
			[]string{"for example BP00000001", "The code of the cost center"}},
		"the lessor's filter": {"leases", nil, []string{"leave it empty for every lessor"}},
		"a watcher's plan": {"watcher", []string{"Only for a metric read from a plan.", "For a money metric"},
			[]string{"the plan category&#39;s code, as PLAN", "For a money metric"}},
		"a change in estimate": {"asset change", []string{"For a change in estimate"}, []string{"For a change in estimate"}},
		"the explorer's year":  {"explorer", []string{`<option value="">Every year</option>`}, []string{"Every year when empty"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			picked, typed := drawn(t, lasPicked(listedOf)[tc.page]), drawn(t, lasPicked(lasUnread)[tc.page])
			for _, want := range tc.picked {
				if !strings.Contains(picked, want) {
					t.Errorf("picked: got no %q", want)
				}
			}
			for _, want := range tc.typed {
				if !strings.Contains(typed, want) {
					t.Errorf("typed: got no %q", want)
				}
				if !strings.Contains(strings.Join(tc.picked, "\n"), want) && strings.Contains(picked, want) {
					t.Errorf("picked: got %q, want it with the typed field alone", want)
				}
			}
		})
	}
}

// TestLasListsWithoutEntries: a kind the workspace has no entries of
// leaves its field typed, as it was: a fiscal year and a period of a
// company without periods, a tenant without a plan category.
func TestLasListsWithoutEntries(t *testing.T) {
	t.Parallel()
	bare := func(kind string, _ ...ds.Entry) Lookup { return Lookup{Kind: kind} }
	pages := lasPicked(bare)
	for page, id := range map[string]string{"revenue run": "revrec-run-year", "lease run": "lease-run-period", "watcher": "metric-plan",
		"schedule": "fixedasset-year", "explorer": "explore-year"} {
		if tag := field(t, drawn(t, pages[page]), id); !strings.HasPrefix(tag, "<input") || strings.Contains(tag, ds.PickAttr) {
			t.Errorf("%s, %s: got %s, want the plain typed field", page, id, tag)
		}
	}
	if got := rehinted(ds.Field{Help: ds.M(i18n.LeaseLessorHint)}, Lookup{Kind: LookupSupplier}, i18n.LeaseLessorPick); got.Help.Key != i18n.LeaseLessorHint {
		t.Errorf("a kind not listed: got the hint %+v, want the field's own", got.Help)
	}
}
