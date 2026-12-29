package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the fields that waited for a kind (lookups_lks.go,
// ADR-0087 As built, lane lks) against each screen's stub with the
// API's lookup: what a person who holds the lookup's permission is
// offered and sends, and what stays typed.

// lksReader holds the lookup's permission for codes and nothing else.
var lksReader = me{permissions: map[string]bool{permLookupCodes: true}}

// lksCodes are the entries' codes, in their order.
func lksCodes(entries []ds.Entry) string {
	codes := make([]string, 0, len(entries))
	for _, e := range entries {
		codes = append(codes, e.Code)
	}
	return strings.Join(codes, " ")
}

// TestGroupAndLanguageLookups: a consolidation group's years are asked
// of the API with the group's code and answered as a drop-down's
// options; without a group the list is empty and the API is not asked;
// a group that is no code is refused. A language tag is searched among
// the API's tags and the workspace's, each once, named in the person's
// language.
func TestGroupAndLanguageLookups(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	_, b, _ := stubStack(t, c.st)
	years := b.get(c.asks(ui.LookupGroupYear, "2026", ui.FieldGroup, "ACME", ds.PickChoose, ds.PickRequired, ui.FieldCompany, ""))
	status(t, "a group's years", years, http.StatusOK)
	holds(t, "a group's years", years.body, `<option value="2025">`, `<option selected value="2026">`)
	if !asked(c.st, "group_code", "ACME") {
		t.Error("a group's years: got the API asked without the group's code, want it")
	}
	before := len(c.asked())
	none := b.get(c.asks(ui.LookupGroupYear, "", ds.PickChoose, ds.PickRequired, ui.FieldCompany, ""))
	status(t, "no group", none, http.StatusOK)
	if strings.Contains(none.body, "2026") || len(c.asked()) != before {
		t.Errorf("no group: got %s and the API asked, want an empty list and no call", none.body)
	}
	if r := b.get(c.asks(ui.LookupGroupYear, "", ui.FieldGroup, "acme; drop")); r.status != http.StatusBadRequest || r.body != "" {
		t.Errorf("a group that is no code: got %d %q, want 400 and nothing", r.status, r.body)
	}
	tags := b.get(c.asks(ui.LookupLanguageTag, "fr", ui.FieldCompany, ""))
	status(t, "the language tags", tags, http.StatusOK)
	holds(t, "the language tags", tags.body, `<option value="fr">fr French</option>`, `<option value="fr-CA">fr-CA Canadian French</option>`)
	if n := strings.Count(tags.body, `value="fr-CA"`); n != 1 {
		t.Errorf("the language tags: got fr-CA %d times, want the API's and the workspace's tag once", n)
	}
	if n := strings.Count(tags.body, "<option"); n > lookupMatches {
		t.Errorf("the language tags: got %d matches, want at most %d", n, lookupMatches)
	}
	own := b.get(c.asks(ui.LookupLanguageTag, "tlh", ui.FieldCompany, ""))
	holds(t, "a tag the tenant's materials carry", own.body, `<option value="tlh">tlh Klingon</option>`)
	if got := languageTagName(context.Background(), "no tag!"); got != "no tag!" {
		t.Errorf("a code that is no tag: got the name %q, want the code itself", got)
	}
}

// TestKeysPicked: an item key is held to the list of the keys in use
// and answered as the list spells it; a key the document holds already
// passes as it is, each key is read once, past the form's bound a key
// is left to the API, and a person who may not read the list is asked
// nothing.
func TestKeysPicked(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	left := 2
	key := s.srv.keysPicked(ctx, lksReader, uuid.Nil, &left, "OLD-KEY")
	for _, tc := range []struct {
		name, key, want string
		why             i18n.Key
		left            int
	}{
		{"no key", "", "", "", 2},
		{"a key the document holds", "OLD-KEY", "OLD-KEY", "", 2},
		{"a key of the list, typed small", "bracket-m8", "BRACKET-M8", "", 1},
		{"the same key again", "bracket-m8", "BRACKET-M8", "", 1},
		{"a key of no entry", "NO-SUCH-KEY", "NO-SUCH-KEY", i18n.DSPickNotListed, 0},
		{"a key past the bound", "ANOTHER", "ANOTHER", "", 0},
	} {
		got, why := key(tc.key)
		if got != tc.want || why != tc.why || left != tc.left {
			t.Errorf("%s: got %q, %q with %d lookups left, want %q, %q with %d", tc.name, got, why, left, tc.want, tc.why, tc.left)
		}
	}
	left = 2
	if got, why := s.srv.keysPicked(ctx, me{}, uuid.Nil, &left)("anything"); got != "anything" || why != "" {
		t.Errorf("a person who may not read the list: got %q, %q, want the key as typed for the API to judge", got, why)
	}
}

// TestGroupPicks: a consolidation's year and period are chosen from the
// group's years, named by their days, and the numbers of its regular
// periods; with no group chosen from those of the groups offered, each
// once and the years unnamed; with more groups than a filter reads, or
// none, the fields stay typed; a list that cannot be read, or that the
// person may not read, leaves them typed and says so.
func TestGroupPicks(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	acme := []ui.Option{{Value: "ACME", Text: "ACME Acme group"}}
	one := s.srv.groupPicks(ctx, lksReader, "ACME", nil)
	if got := lksCodes(one.Years.Entries); got != "2025 2026" || one.Years.Entries[1].Name == "" || one.Years.Unread {
		t.Errorf("a group's years: got %q (%+v), want 2025 and 2026 with their days", got, one.Years)
	}
	if got := lksCodes(one.Periods.Entries); got != "1 11 12" {
		t.Errorf("a group's periods: got %q, want the numbers 1, 11 and 12", got)
	}
	every := s.srv.groupPicks(ctx, lksReader, "", append(slices.Clone(acme), acme...))
	if got := lksCodes(every.Years.Entries); got != "2025 2026" || every.Years.Entries[0].Name != "" {
		t.Errorf("the groups' years: got %q (%+v), want each year once and unnamed", got, every.Years)
	}
	many := make([]ui.Option, maxYearCompanies+1)
	for i := range many {
		many[i] = acme[0]
	}
	for name, groups := range map[string][]ui.Option{"too many groups": many, "no group": nil} {
		if l := s.srv.groupYears(ctx, lksReader, "", groups); len(l.Entries) != 0 || l.Unread || l.Listed {
			t.Errorf("%s: got %+v, want the typed field", name, l)
		}
	}
	for name, l := range map[string]ui.Lookup{
		"a group the API refuses":            s.srv.groupYears(ctx, lksReader, "OTHER", nil),
		"a group the API refuses, of others": s.srv.groupYears(ctx, lksReader, "", []ui.Option{acme[0], {Value: "OTHER"}}),
		"a person who may not read the list": s.srv.groupYears(ctx, me{}, "ACME", nil),
		"the groups, not read":               s.srv.groupYears(ctx, me{}, "", acme),
	} {
		if !l.Unread || len(l.Entries) != 0 {
			t.Errorf("%s: got %+v, want a list not read", name, l)
		}
	}
}

// TestConsolidationPagesPick: the runs' filters and the new run's form
// choose the fiscal year and the period from the group's, the form's
// year asked for again with the group; the group's asset history sheet
// chooses its year; a run's balances search the group chart's accounts;
// all under the lookup's permission, the lists asked with the group's
// code.
func TestConsolidationPagesPick(t *testing.T) {
	t.Parallel()
	run, final, open := uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, picking(consolPerms...)...)
	_, b, _ := stubStack(t, st)
	st.offer(t, nil)
	list := []string{`<select`, `data-erp-pick="list"`}
	runs := b.get("/consolidation?group_code=ACME&fiscal_year=2026&period=11")
	status(t, "the runs", runs, http.StatusOK)
	wantPicks(t, "the runs", runs.body, map[string][]string{"filter-year": list, "filter-period": list,
		"start-year": {`<select`, `hx-get="/lookups/group-fiscal-year"`, `hx-include="#start-group"`}, "start-period": list})
	holds(t, "the runs", runs.body, `<option selected value="2026">`, `<option selected value="11">11`, `<option value="12">12`)
	if !asked(st, "group_code", "ACME") {
		t.Error("the runs: got the lists asked without the group's code, want it")
	}
	every := b.get("/consolidation")
	status(t, "the runs of every group", every, http.StatusOK)
	wantPicks(t, "the runs of every group", every.body, map[string][]string{"filter-year": list, "filter-period": list})
	st.mu.Lock()
	st.routes["GET /v1/consolidation-groups/ACME/asset-history-sheet"] = answer(404, problemJSON(404, "consolidation.group_unknown"))
	st.mu.Unlock()
	sheet := b.get(ui.ConsolAssetSheetPath + "?fiscal_year=2026")
	wantPicks(t, "the group's asset history sheet", sheet.body, map[string][]string{"consol-sheet-year": list})
	balances := b.get("/consolidation/" + run.String() + "?" + ui.TabParam + "=" + ui.ConsolBalances + "&group_account=G1250")
	status(t, "a run's balances", balances, http.StatusOK)
	wantPicks(t, "a run's balances", balances.body, map[string][]string{
		"balances-account": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/group-account"`, `value="G1250"`}})
}

// TestConsolidationPagesTyped: a person without the lookup's permission
// types the year, the period and the group account as before.
func TestConsolidationPagesTyped(t *testing.T) {
	t.Parallel()
	run, final, open := uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, consolPerms...)
	_, b, _ := stubStack(t, st)
	for path, ids := range map[string][]string{"/consolidation?group_code=ACME": {"filter-year", "filter-period", "start-year", "start-period"},
		"/consolidation/" + run.String() + "?" + ui.TabParam + "=" + ui.ConsolBalances: {"balances-account"}} {
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		for _, id := range ids {
			if tag := controlOf(t, r.body, id); !strings.HasPrefix(tag, "<input") || strings.Contains(tag, "hx-get") {
				t.Errorf("%s, %s: got %s, want the typed field", path, id, tag)
			}
		}
	}
}

// TestMetricsPickWithoutTheModel: a person who reads the metrics' pick
// list and not the analytics model chooses a watcher's metric from the
// list, on its form and in the watchers' filter; with the model read
// the form keeps the model's own choice.
func TestMetricsPickWithoutTheModel(t *testing.T) {
	// Not parallel: its cases change the one stub's permissions.
	ms, b := newMetricStub(t)
	ms.st.offer(t, nil)
	list := []string{`<select`, `data-erp-pick="list"`}
	ms.perms.Store(picking(lacking(metricPerms, permSpendAnalytics)...))
	form := b.get("/metric-watchers/new")
	status(t, "the form, no model", form, http.StatusOK)
	wantPicks(t, "the form, no model", form.body, map[string][]string{"metric-metric": list})
	holds(t, "the form, no model", form.body, `value="spend">spend Spend</option>`, `value="revenue">revenue Revenue</option>`)
	watchers := b.get("/metric-watchers?metric=spend")
	status(t, "the watchers", watchers, http.StatusOK)
	wantPicks(t, "the watchers", watchers.body, map[string][]string{"metric-metric": list})
	holds(t, "the watchers", watchers.body, `<option selected value="spend">spend Spend</option>`)
	if !ms.queried("metric", "spend") {
		t.Error("the watchers: got no list asked for the metric chosen, want it")
	}
	ms.perms.Store(picking(metricPerms...))
	model := b.get("/metric-watchers/new")
	status(t, "the form, the model read", model, http.StatusOK)
	if tag := controlOf(t, model.body, "metric-metric"); !strings.HasPrefix(tag, "<select") || strings.Contains(tag, "data-erp-pick") {
		t.Errorf("the form, the model read: got %s, want the model's own choice", tag)
	}
	ms.perms.Store(lacking(metricPerms, permSpendAnalytics))
	typed := b.get("/metric-watchers/new")
	status(t, "the form, neither read", typed, http.StatusOK)
	if tag := controlOf(t, typed.body, "metric-metric"); !strings.HasPrefix(tag, "<input") {
		t.Errorf("the form, neither read: got %s, want the typed field", tag)
	}
}

// TestExplorerPicksWithoutTheModel: the explorer and the forecast choose
// their metric from the metrics' pick list when the model cannot be
// read.
func TestExplorerPicksWithoutTheModel(t *testing.T) {
	t.Parallel()
	es, _, b := newExploreStub(t, lookupPermissions...)
	es.st.offer(t, nil)
	es.mu.Lock()
	es.answers["GET /v1/analytics-model"] = answer(503, problemJSON(503, "platform.unavailable"))
	es.mu.Unlock()
	for path, id := range map[string]string{ui.ExplorePath: "explore-metric", ui.ExploreForecastPath: "forecast-metric"} {
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		wantPicks(t, path, r.body, map[string][]string{id: {`<select`, `data-erp-pick="list"`}})
		holds(t, path, r.body, `value="spend">spend Spend</option>`)
	}
}

// TestMaterialLanguagesPicked: a material's language and its further
// descriptions' are searched among the language tags and held to them:
// a tag of the list is sent, with a region too; one that is no entry is
// said on its field and nothing is sent.
func TestMaterialLanguagesPicked(t *testing.T) {
	t.Parallel()
	o := newMaterialFormStub(t, picking(materialWriters...)...)
	_, b, token := stubStack(t, o.stubbed)
	o.offer(t, nil)
	path := ui.NewMaterialPath + "?" + ui.FieldCompany + "=" + o.company.String()
	form := b.get(path)
	status(t, "the form", form, http.StatusOK)
	search := []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/language-tag"`}
	wantPicks(t, "the form", form.body, map[string][]string{"materialform-language": search, "line-1-text_language": search})
	sent := func(language, text string) response {
		*o.sent = ""
		return b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, url.Values{"csrf_token": {token},
			ui.FieldMaterialFormDescription: {"Bracket"}, ui.FieldMaterialFormBaseUnit: {"EA"}, ui.FieldMaterialFormGroup: {"BOLTS"},
			ui.FieldMaterialFormLanguage: {language}, ui.FieldMaterialFormReason: {"New line"},
			ui.FieldMaterialFormTextLang: {text}, ui.FieldMaterialFormText: {"Équerre"},
			ui.FieldMaterialFormUnitCode: {"KG"}, ui.FieldMaterialFormNumerator: {"20"}, ui.FieldMaterialFormDenominator: {"1"}}))
	}
	if r := sent("fr-CA", "pt-BR"); r.status != http.StatusSeeOther {
		t.Fatalf("tags of the list: got %d, want the material made: %s", r.status, r.page(t).mainText())
	}
	holds(t, "tags of the list", *o.sent, `"description_language":"fr-CA"`, `"language":"pt-BR"`)
	for name, tags := range map[string][2]string{"a language of no entry": {"qq-ZZ", "fr"}, "a description's language of no entry": {"en", "qq"}} {
		r := sent(tags[0], tags[1])
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
		if *o.sent != "" {
			t.Errorf("%s: got %s sent, want nothing", name, *o.sent)
		}
	}
	edit := ui.MaterialEditPath(o.material.String())
	changed := materialSent(t, b, edit, url.Values{"csrf_token": {token}, ui.FieldMaterialFormTextLang: {"qq"}, ui.FieldMaterialFormReason: {"Why"}})
	r := b.do(http.MethodPost, edit, changed)
	status(t, "a change, a description's language of no entry", r, http.StatusUnprocessableEntity)
	holds(t, "a change, a description's language of no entry", r.page(t).mainText(), notListed)
}

// TestItemKeyFiltersPick: the sales prices' and the segment margin's
// filters search the item keys in use, in the company chosen, and list
// whatever key the address names: a filter finds what was recorded
// under a key, in the list today or not.
func TestItemKeyFiltersPick(t *testing.T) {
	t.Parallel()
	search := []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/item-key"`}
	t.Run("sales prices", func(t *testing.T) {
		t.Parallel()
		o := newOrderEntryStub(t, picking(permReadSalesOrders, permOrderEntryPrices, permReadCompanies)...)
		_, b, _ := stubStack(t, o.stubbed)
		o.offer(t, nil)
		r := b.get(ui.SalesPricesPath + "?" + ui.FieldOrderEntryKey + "=GONE-KEY")
		status(t, "the prices", r, http.StatusOK)
		wantPicks(t, "the prices", r.body, map[string][]string{"prices-key": append(slices.Clone(search), `value="GONE-KEY"`, `hx-include="#prices-company"`)})
		if !asked(o.stubbed, "item_key", "GONE-KEY") {
			t.Error("the prices: got no list asked for the key the address names, want it")
		}
	})
	t.Run("segment margin", func(t *testing.T) {
		t.Parallel()
		x := newCoReportStub()
		st := x.segmentStub(t)
		st.routes["GET /v1/me"] = answer(200, meJSON(picking(coReportPerms...)...))
		_, b, _ := stubStack(t, st)
		st.offer(t, nil)
		r := b.get("/segment-margin?item_key=K-1")
		status(t, "the segment margin", r, http.StatusOK)
		wantPicks(t, "the segment margin", r.body, map[string][]string{"co-itemkey": append(slices.Clone(search), `value="K-1"`)})
		if !asked(st, "item_key", "K-1") {
			t.Error("the segment margin: got no report asked for the key the address names, want it")
		}
	})
}

// TestContractDraftKeepsItsKeys: a draft's change sends back the keys
// the draft holds, whatever the list holds today, and holds a key typed
// anew to the list.
func TestContractDraftKeepsItsKeys(t *testing.T) {
	t.Parallel()
	c := newContractStub(picking(permReadContracts, permManageContracts, permReadCompanies)...)
	pickLists(t, c.st, map[string][]gen.LookupEntry{"supplier": {withID("BP100001", "Acme Supplies", c.supplier)},
		"account": {withID("6420", "Office supplies", c.account)}, "item_key": {entry("DESK-01", "Desks")}})
	var got sentCall
	c.st.routes["PATCH /v1/contracts/"+c.draft.String()] = receive(&got, 200, contractJSON(c.draft, c.company, c.supplier, c.account, kindContract, "draft", ""))
	_, b, token := stubStack(t, c.st)
	path := ui.ContractEditPath(c.draft.String())
	form := func(keys ...string) url.Values {
		v := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "valid_from": {"2026-01-01"},
			"valid_to": {"2027-06-30"}, "target_value": {"60000.00"}}
		for i, k := range keys {
			for name, value := range map[string]string{"item_key": k, "item_description": fmt.Sprintf("Item %d", i), "item_price": "420.00", "item_price_unit": "1",
				"item_unit": "EA", "item_account": "6420"} {
				v.Add(name, value)
			}
		}
		return v
	}
	if r := b.do(http.MethodPost, path, form("CHAIR-01", "desk-01")); r.status != http.StatusSeeOther {
		t.Fatalf("the draft's key and one of the list: got %d, want the draft saved: %s", r.status, r.page(t).mainText())
	}
	holds(t, "the draft sent", got.body, `"material_key":"CHAIR-01"`, `"material_key":"DESK-01"`)
	got = sentCall{}
	r := b.do(http.MethodPost, path, form("CHAIR-01", "NO-SUCH-KEY"))
	status(t, "a new key of no entry", r, http.StatusUnprocessableEntity)
	holds(t, "a new key of no entry", r.page(t).mainText(), notListed)
	if got.body != "" {
		t.Errorf("a new key of no entry: got %s sent, want nothing", got.body)
	}
}
