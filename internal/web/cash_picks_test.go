package web

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// kindsAsked serves the API's pick lists on st as the lookup stub does
// and tells the kinds asked for so far, each with its company, sorted.
func kindsAsked(t *testing.T, st *stubbed) func() []string {
	t.Helper()
	lists := newLookupStub(t)
	var mu sync.Mutex
	var asked []string
	st.mu.Lock()
	st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, strings.TrimPrefix(r.URL.Path, "/v1/lookups/")+"|"+r.URL.Query().Get("legal_entity_id"))
		mu.Unlock()
		lists.serve()(w, r)
	}
	st.mu.Unlock()
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(asked)
		slices.Sort(out)
		asked = nil
		return out
	}
}

// wantPicks checks the page's controls, by id, for what each one's
// opening tag must hold.
func wantPicks(t *testing.T, name, body string, wants map[string][]string) {
	t.Helper()
	for id, parts := range wants {
		got := controlOf(t, body, id)
		for _, want := range parts {
			if !strings.Contains(got, want) {
				t.Errorf("%s, %s: got %s, want %s in it", name, id, got, want)
			}
		}
	}
}

// TestCashFiltersArePickLists: the lines behind the actuals, the flows
// behind the forecast, a snapshot's lines and the documents behind the
// variance name their currency and their liquidity item from drop-downs
// of the API's pick lists, read under the lookup's permission for codes
// alone, the tenant's (no company asked); what the address names is
// chosen. A person without that permission types both, each field
// saying so, and no list is read.
func TestCashFiltersArePickLists(t *testing.T) {
	t.Parallel()
	ls, b, _ := newLiqStub(t, permReadCashForecast, permReadCompanies, permLookupCodes)
	asked := kindsAsked(t, ls.st)
	pages := map[string]string{
		"lines":     "/cash/actuals/lines?currency=AED&liquidity_item=TAX",
		"snapflows": "/cash/snapshots/" + ls.snapshot.String() + "/flows?currency=AED&liquidity_item=TAX",
		"vdocs":     "/cash/variance/documents?currency=AED&liquidity_item=TAX",
	}
	for name, path := range pages {
		r := b.get(path)
		status(t, name, r, http.StatusOK)
		wantPicks(t, name, r.body, map[string][]string{
			name + "-currency": {`<select`, `data-erp-pick="list"`, `name="currency"`},
			name + "-item":     {`<select`, `data-erp-pick="list"`, `name="liquidity_item"`},
		})
		holds(t, name, r.body, `<option selected value="AED">AED UAE Dirham</option>`, `<option value="CAD">CAD Canadian Dollar</option>`,
			`<option selected value="TAX">TAX Taxes</option>`, `<option value="OPS">OPS Operations</option>`, `<option value="">Every liquidity item</option>`)
		if got, want := asked(), []string{"currency|", "liquidity_item|"}; !slices.Equal(got, want) {
			t.Errorf("%s: got the lists %q read, want %q", name, got, want)
		}
	}
	ls.set("GET /v1/me", answer(200, meJSON(permReadCashForecast, permReadCompanies)))
	for name, path := range pages {
		r := b.get(path)
		status(t, name+", lists not readable", r, http.StatusOK)
		wantPicks(t, name+", lists not readable", r.body, map[string][]string{
			name + "-currency": {`<input`, `type="text"`, `value="AED"`},
			name + "-item":     {`<input`, `type="text"`, `value="TAX"`},
		})
		// A filter bar's field stays as it was, without the hint, which
		// breaks the bar's line (TestFilterBarsInTheBrowser).
		if strings.Contains(r.body, "data-erp-pick") || strings.Contains(r.body, "You may not see this list") {
			t.Errorf("%s, lists not readable: got a pick or its hint in the bar, want the plain fields", name)
		}
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("lists not readable: got %q read, want none", got)
	}
}

// TestCashFlowsFilterPicks: the flows behind the forecast offer the
// same two drop-downs, the company's own currency chosen when the
// address names none.
func TestCashFlowsFilterPicks(t *testing.T) {
	t.Parallel()
	company, bank := uuid.New(), uuid.New()
	st := cashStub(company, bank)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadCashForecast, permReadCompanies, permLookupCodes))
	asked := kindsAsked(t, st)
	_, b, _ := stubStack(t, st)
	r := b.get("/cash/forecast/flows?liquidity_item=OPS")
	status(t, "the flows", r, http.StatusOK)
	wantPicks(t, "the flows", r.body, map[string][]string{
		"flows-currency": {`<select`, `data-erp-pick="list"`, `aria-required="true"`},
		"flows-item":     {`<select`, `data-erp-pick="list"`},
	})
	holds(t, "the flows", r.body, `<option selected value="AED">AED UAE Dirham</option>`, `<option selected value="OPS">OPS Operations</option>`)
	if got, want := asked(), []string{"currency|", "liquidity_item|"}; !slices.Equal(got, want) {
		t.Errorf("the flows: got the lists %q read, want %q", got, want)
	}
}

// TestMemoFormSendsWhatWasPicked: a person who may write memo records
// and holds the lookup's permission for codes picks the record's
// currency and its liquidity item from drop-downs, on the new record's
// form and on a record's change, and the record is sent with the codes
// picked; a form sent wrong is drawn again with the lists and what was
// picked chosen.
func TestMemoFormSendsWhatWasPicked(t *testing.T) {
	t.Parallel()
	ls, b, token := newLiqStub(t, permWriteMemos, permReadMemos, permReadCompanies, permLookupCodes)
	asked := kindsAsked(t, ls.st)
	c, id := ls.company.String(), ls.memo.String()
	for name, path := range map[string]string{"new": "/cash/memo-records/new", "change": "/cash/memo-records/" + id + "/edit"} {
		r := b.get(path)
		status(t, name, r, http.StatusOK)
		wantPicks(t, name, r.body, map[string][]string{
			"memo-currency": {`<select`, `data-erp-pick="list"`, `name="currency"`, `aria-required="true"`},
			"memo-item":     {`<select`, `data-erp-pick="list"`, `name="liquidity_item"`, `aria-required="true"`},
		})
		holds(t, name, r.body, `value="CAD">CAD Canadian Dollar</option>`, `value="TAX">TAX Taxes</option>`)
		if got, want := asked(), []string{"currency|", "liquidity_item|"}; !slices.Equal(got, want) {
			t.Errorf("%s: got the lists %q read, want %q", name, got, want)
		}
	}
	picked := []string{"legal_entity_id", c, "amount", "1500.00", "currency", "CAD", "liquidity_item", "TAX", "value_date", "2026-12-10"}
	sends(t, ls, "create", b.do("POST", "/cash/memo-records/new", form(token, picked...)), http.StatusSeeOther, "/cash/memo-records/"+id+"?done=saved",
		rMemo, `"currency":"CAD"`, `"liquidity_item":"TAX"`)
	sends(t, ls, "change", b.do("POST", "/cash/memo-records/"+id+"/edit", form(token, picked...)), http.StatusSeeOther,
		"/cash/memo-records/"+id+"?done=changed", rMemoEdit, `"liquidity_item":"TAX"`)
	r := b.do("POST", "/cash/memo-records/new", form(token, "legal_entity_id", c, "amount", "", "currency", "CAD", "liquidity_item", "TAX"))
	status(t, "sent wrong", r, http.StatusUnprocessableEntity)
	holds(t, "sent wrong", r.body, `<option selected value="CAD">CAD Canadian Dollar</option>`, `<option selected value="TAX">TAX Taxes</option>`)
}
