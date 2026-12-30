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
	"golang.org/x/text/language"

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
// a group that is no code is refused. A group's periods are answered as
// the numbers a period's field holds, each once, so the new run's
// drop-down asked for again with another group gets what it sends. A
// language tag is searched in the workspace's own list, by code or by
// name, named in the person's language, and the API is not asked.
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
	periods := b.get(c.asks(ui.LookupGroupPeriod, "11", ui.FieldGroup, "ACME", ds.PickChoose, ds.PickRequired, ui.FieldCompany, ""))
	status(t, "a group's periods", periods, http.StatusOK)
	holds(t, "a group's periods", periods.body, `<option value="1">`, `<option selected value="11">`, `<option value="12">`)
	if strings.Contains(periods.body, "2026-11") {
		t.Errorf("a group's periods: got %s, want the periods' numbers alone, which the field holds", periods.body)
	}
	before = len(c.asked())
	tags := b.get(c.asks(ui.LookupLanguageTag, "fr", ui.FieldCompany, ""))
	status(t, "the language tags", tags, http.StatusOK)
	holds(t, "the language tags", tags.body, `<option value="fr">fr French</option>`, `<option value="fr-CA">fr-CA Canadian French</option>`)
	if n := strings.Count(tags.body, "<option"); n > lookupMatches {
		t.Errorf("the language tags: got %d matches, want at most %d", n, lookupMatches)
	}
	holds(t, "a tag by its name", b.get(c.asks(ui.LookupLanguageTag, "Canadian Fr", ui.FieldCompany, "")).body, `<option value="fr-CA">fr-CA Canadian French</option>`)
	if n := len(c.asked()) - before; n != 0 {
		t.Errorf("the language tags: got the API asked %d times, want the workspace's own list alone", n)
	}
	french := i18n.With(context.Background(), i18n.Locale{Tag: language.MustParse("fr-CA")})
	list := languageTags(french)
	if !slices.IsSortedFunc(list, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) }) {
		t.Error("the language tags: got them out of their codes' order, want by code")
	}
	for _, e := range list {
		if !materialLanguage.MatchString(e.Code) || e.Name == "" {
			t.Errorf("the language tags: got %q named %q, want a tag a material takes with a name", e.Code, e.Name)
		}
		if e.Code == "pt-BR" && e.Name != "portugais brésilien" {
			t.Errorf("pt-BR in French: got %q, want portugais brésilien", e.Name)
		}
	}
}

// TestLanguagesPicked: a material's tags are held to the workspace's
// list, whoever asks (the list needs no permission); a tag the material
// holds already passes as it is, though the list does not hold it; a
// field said wrong already keeps what was said.
func TestLanguagesPicked(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t)
	s, _, _ := stubStack(t, c.st)
	typed := newMaterialTyped()
	typed.v[ui.FieldMaterialFormLanguage] = "qq-ZZ"
	lang := func(tag string) materialLine {
		return materialLine{v: map[string]string{ui.FieldMaterialFormTextLang: tag}}
	}
	typed.texts = []materialLine{lang("fr-CA"), lang("en-Latn-CA"), lang("qq"), lang(""), lang("zz")}
	typed.texts[4].fail(ui.FieldMaterialFormTextLang, i18n.MaterialFormLanguageInvalid)
	s.srv.languagesPicked(context.Background(), me{}, &typed, "en-Latn-CA")
	if got := typed.errs[ui.FieldMaterialFormLanguage].Key; got != i18n.DSPickNotListed {
		t.Errorf("the description's language of no entry: got %q said, want %q", got, i18n.DSPickNotListed)
	}
	for i, want := range []i18n.Key{"", "", i18n.DSPickNotListed, "", i18n.MaterialFormLanguageInvalid} {
		if got := typed.texts[i].errs[ui.FieldMaterialFormTextLang]; got != want {
			t.Errorf("line %d (%s): got %q said, want %q", i+1, typed.texts[i].v[ui.FieldMaterialFormTextLang], got, want)
		}
	}
	said := newMaterialTyped()
	said.v[ui.FieldMaterialFormLanguage] = "qq-ZZ"
	said.fail(ui.FieldMaterialFormLanguage, i18n.MaterialFormLanguageInvalid)
	s.srv.languagesPicked(context.Background(), me{}, &said)
	if got := said.errs[ui.FieldMaterialFormLanguage].Key; got != i18n.MaterialFormLanguageInvalid {
		t.Errorf("a language said wrong already: got %q, want what was said kept", got)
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
	// Two keys that differ in case alone are two keys: the one typed is the one answered.
	left = 8
	exact := s.srv.keysPicked(ctx, lksReader, uuid.Nil, &left)
	for _, typed := range []string{"widget-x", "WIDGET-X"} {
		if got, why := exact(typed); got != typed || why != "" {
			t.Errorf("of two keys that differ in case, %s: got %q, %q, want the key as typed", typed, got, why)
		}
	}
	// An entry spelled as typed that is no longer chosen anew decides: a held key is refused, never answered by the other key.
	if got, why := exact("Gone-Y"); got != "Gone-Y" || why != i18n.DSPickNotListed {
		t.Errorf("a blocked key beside one of another case: got %q, %q, want it refused as typed", got, why)
	}
	if got, why := exact("gone-y"); got != "GONE-Y" || why != "" {
		t.Errorf("a key of no exact entry: got %q, %q, want the entry it names whatever its case", got, why)
	}
	// A purchasing document's key is suggested, not held: one of the list as the list spells it, another as typed.
	suggested := keysSuggested(exact)
	for typed, want := range map[string]string{"chair-01": "CHAIR-01", "Cleaning-2027": "Cleaning-2027", "Gone-Y": "Gone-Y", "old-z": "old-z"} {
		if got := suggested(typed); got != want {
			t.Errorf("a suggested key %s: got %q, want %q", typed, got, want)
		}
	}
	// With the list unread a suggested key goes as typed, for the API to judge.
	c.st.routes["GET /v1/lookups/"] = answer(502, problemJSON(502, "x"))
	left = 2
	if got := keysSuggested(s.srv.keysPicked(ctx, lksReader, uuid.Nil, &left))("chair-01"); got != "chair-01" {
		t.Errorf("a suggested key, the list unread: got %q, want it as typed", got)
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
	if r := b.do(http.MethodPost, path, form("CHAIR-01", "Not-In-Use-Yet")); r.status != http.StatusSeeOther {
		t.Fatalf("a key not in use yet: got %d, want the draft saved: %s", r.status, r.page(t).mainText())
	}
	holds(t, "a key not in use yet", got.body, `"material_key":"CHAIR-01"`, `"material_key":"Not-In-Use-Yet"`)
}
