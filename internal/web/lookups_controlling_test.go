package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the Controlling screens (lookup roll-out, wave 3,
// lane lc) against a stubbed API: what each page offers of the API's
// lookup, and what a send finds through it under the lookup's
// permissions alone.

// lcLists is the API's lookup for a Controlling stub: the lists of
// newLookupStub with the lane's own kinds, and ids on the entries a send
// names (given as "kind code").
func lcLists(t *testing.T, ids map[string]uuid.UUID) *lookupStub {
	t.Helper()
	l := newLookupStub(t)
	l.lists["cost_center"] = []gen.LookupEntry{entry("1000", "Administration"), entry("2000", "Sales"), entry("3000", "Closed")}
	l.lists["cost_center"][2].Inactive = gen.NewOptBool(true)
	l.lists["account"] = []gen.LookupEntry{entry("520000", "Office costs"), entry("699000", "Assessments")}
	l.lists["profit_center"] = []gen.LookupEntry{entry("PC1", "Retail")}
	l.lists["internal_order"] = []gen.LookupEntry{entry("IO-1", "Trade fair"), entry("IO-2", "Roof repair")}
	l.lists["internal_order_type"] = []gen.LookupEntry{entry("INV", "Investment"), entry("OVH", "Overhead")}
	l.lists["cost_center_category"] = []gen.LookupEntry{entry("ADMIN", "Administration"), entry("PROD", "Production")}
	l.lists["fiscal_period"] = append(l.lists["fiscal_period"], entry("2026-11", "2026-11-01/2026-11-30"))
	for kind, list := range l.lists {
		for i, e := range list {
			if id, named := ids[kind+" "+e.Code]; named {
				l.lists[kind][i].ID = gen.NewOptUUID(id)
			}
		}
	}
	return l
}

// lcRefused counts the calls of the records' own lists, each refused: a
// person who holds the lookup's permissions alone never needs them.
func lcRefused(routes map[string]http.HandlerFunc, own *atomic.Int32, paths ...string) {
	for _, path := range paths {
		routes[path] = func(w http.ResponseWriter, r *http.Request) {
			own.Add(1)
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
		}
	}
}

// lcSend sends the form of page that posts to action with the fields
// typed, its token, key, If-Match and company the form's own.
func lcSend(t *testing.T, b *browser, page, action string, typed url.Values) response {
	t.Helper()
	f := formTo(b.get(page).page(t), action)
	if f == nil {
		t.Fatalf("%s: got no form to %s", page, action)
	}
	for _, name := range []string{"csrf_token", "idempotency_key", "if_match", "legal_entity_id"} {
		if v := field(f, name); v != "" && typed.Get(name) == "" {
			typed.Set(name, v)
		}
	}
	return b.do(http.MethodPost, action, typed)
}

// lcControls checks what the controls of a page hold.
func lcControls(t *testing.T, what, body string, controls map[string][]string) {
	t.Helper()
	for id, wants := range controls {
		if !strings.Contains(body, ` id="`+id+`"`) {
			t.Errorf("%s: got no control %s in the page", what, id)
			continue
		}
		got := controlOf(t, body, id)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s, %s: got %s, want %s in it", what, id, got, want)
			}
		}
	}
}

// TestAllocationsUnderTheLookupAlone: a person who holds the lookup's
// permissions and no read of the cost centers or the accounts fills the
// allocations' forms from their lists. A new cycle's sender, receiver
// and assessment account are searched in the company's lists and found
// there with the ids the cycle takes, a posting's cost center too; a
// key figure's unit, and a run's and a posting's fiscal year and period,
// are drop-downs, and the runs' and a key figure's filters offer the
// years and periods. A code that is no entry of its list, a cost center
// no longer chosen and a unit the list does not hold say "Choose an
// entry from the list." and nothing is sent. The records' own lists are
// never read.
func TestAllocationsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	as, b, _ := newAllocStub(t)
	as.perms.Store(append(lacking(allocPerms, permReadCenters, permReadAccounts), lookupPermissions...))
	var own atomic.Int32
	lcRefused(as.st.routes, &own, "GET /v1/cost-centers", "GET /v1/accounts")
	as.st.routes["GET /v1/lookups/"] = lcLists(t, map[string]uuid.UUID{"cost_center 1000": as.admin, "cost_center 2000": as.sales,
		"cost_center 3000": uuid.New(), "account 699000": as.account}).serve()
	company := "legal_entity_id=" + as.company.String()
	cycles, key := "/allocation-cycles/new?"+company, "/key-figures/"+as.key.String()
	for what, tc := range map[string]struct {
		path     string
		controls map[string][]string
	}{
		"a new cycle": {cycles, map[string][]string{
			"alloc-cycle-sender":  {`data-erp-pick="search"`, `hx-get="/lookups/cost-center?` + company + `"`},
			"alloc-cycle-account": {`data-erp-pick="search"`, `hx-get="/lookups/account?` + company + `"`},
			"line-1-receiver":     {`data-erp-pick="search"`, `hx-get="/lookups/cost-center?` + company + `"`}}},
		"a run":           {"/allocation-cycles/" + as.cycle.String() + "/run", map[string][]string{"alloc-run-year": {`<select`}, "alloc-run-period": {`<select`}}},
		"a posting":       {key + "/post", map[string][]string{"alloc-post-year": {`<select`}, "alloc-post-period": {`<select`}, "line-1-cost_center": {`data-erp-pick="search"`}}},
		"a new key":       {"/key-figures/new", map[string][]string{"alloc-key-unit": {`<select`, `data-erp-pick="list"`}}},
		"the runs":        {"/allocation-runs", map[string][]string{"alloc-runs-year": {`<select`}, "alloc-runs-period": {`<select`}}},
		"a company's":     {"/allocation-runs?" + company, map[string][]string{"alloc-runs-year": {`<select`}, "alloc-runs-period": {`<select`}}},
		"a key's values":  {key + "?fiscal_year=2026&period=11", map[string][]string{"alloc-key-year": {`<select`}, "alloc-key-period": {`<select`}}},
		"a key not asked": {key, map[string][]string{"alloc-key-year": {`<select`}, "alloc-key-period": {`<select`}}},
	} {
		r := b.get(tc.path)
		status(t, what, r, http.StatusOK)
		lcControls(t, what, r.body, tc.controls)
	}
	holds(t, "a key's values", b.get(key+"?fiscal_year=2026&period=11").body, `<option selected value="11">11 2026-11-01/2026-11-30</option>`)

	cycle := func(sender, receiver, account string) response {
		return lcSend(t, b, cycles, "/allocation-cycles/new", url.Values{"code": {"shared"}, "name": {"Shared services"}, "kind": {"assessment"},
			"share_basis": {"fixed_percentages"}, "sender": {sender}, "receiver": {receiver}, "percentage": {"100"}, "assessment_account": {account}})
	}
	status(t, "a cycle", cycle("1000", "2000", "699000"), http.StatusSeeOther)
	sent, _ := as.last("createAllocationCycle")
	for field, id := range map[string]uuid.UUID{"sender_cost_center_id": as.admin, "cost_center_id": as.sales, "assessment_account_id": as.account} {
		if want := fmt.Sprintf(`%q:%q`, field, id); !strings.Contains(sent.body, want) {
			t.Errorf("a cycle: got %s sent, want %s in it", sent.body, want)
		}
	}
	for what, r := range map[string]response{"a sender the list does not hold": cycle("9999", "2000", ""),
		"a receiver no longer chosen": cycle("1000", "3000", ""), "an account the list does not hold": cycle("1000", "2000", "111111")} {
		status(t, what, r, http.StatusUnprocessableEntity)
		holds(t, what, r.page(t).mainText(), "Choose an entry from the list.")
	}
	if n := as.writes("createAllocationCycle"); n != 1 {
		t.Errorf("got %d cycles sent, want the one whose codes the lists hold", n)
	}

	post := func(center string) response {
		return lcSend(t, b, key+"/post", key+"/post", url.Values{"fiscal_year": {"2026"}, "period": {"11"}, "cost_center": {center}, "value": {"3"}})
	}
	status(t, "a posting", post("2000"), http.StatusSeeOther)
	if sent, _ := as.last("createStatisticalKeyFigurePosting"); !strings.Contains(sent.body, as.sales.String()) {
		t.Errorf("a posting: got %s sent, want the cost center picked, %s", sent.body, as.sales)
	}
	r := post("9999")
	status(t, "a posting's cost center the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a posting's cost center the list does not hold", r.page(t).mainText(), "Choose an entry from the list.")

	unit := func(code string) response {
		return lcSend(t, b, "/key-figures/new", "/key-figures/new", url.Values{"legal_entity_id": {as.company.String()}, "code": {"empl"},
			"name": {"Employees"}, "unit": {code}})
	}
	status(t, "a key figure", unit("EA"), http.StatusSeeOther)
	r = unit("ZZ")
	status(t, "a unit the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a unit the list does not hold", r.page(t).mainText(), "Choose an entry from the list.")
	if n := as.writes("createStatisticalKeyFigure"); n != 1 {
		t.Errorf("got %d key figures sent, want the one whose unit the list holds", n)
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the cost centers or the accounts read %d times, want none: the lookup finds what was picked", n)
	}
}

// TestPeriodsAmongCompanies: a filter of every company offers the period
// numbers its companies hold, each once and unnamed, read a call a
// company; a company's list the API refuses, and more companies than
// the lists are read for, leave the period typed, as a person without
// the lookup's permission and one who sees no company type it.
func TestPeriodsAmongCompanies(t *testing.T) {
	t.Parallel()
	as, b, _ := newAllocStub(t)
	as.perms.Store(append(slices.Clone(allocPerms), lookupPermissions...))
	lists := lcLists(t, nil)
	as.st.routes["GET /v1/lookups/"] = lists.serve()
	body := b.get("/allocation-runs").body
	holds(t, "every company's periods", body, `<option value="11">11</option>`, `<option value="13">13</option>`)
	typed := func(what string) {
		t.Helper()
		if got := controlOf(t, b.get("/allocation-runs").body, "alloc-runs-period"); !strings.Contains(got, "<input") {
			t.Errorf("%s: got %s, want the period typed", what, got)
		}
	}
	as.st.routes["GET /v1/lookups/fiscal_period"] = answer(403, problemJSON(403, "identity.permission_missing"))
	typed("a company's periods refused")
	delete(as.st.routes, "GET /v1/lookups/fiscal_period")
	many := make([]string, maxYearCompanies+1)
	for i := range many {
		many[i] = companyJSON(uuid.New(), fmt.Sprint(5000+i), fmt.Sprint("Company ", i), "CA", "CAD")
	}
	as.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+strings.Join(many, ",")+`]}`)
	typed("more companies than the periods are read for")
	as.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[]}`)
	typed("no company")
	as.perms.Store(allocPerms)
	typed("without the lookup's permission")
	if got := b.get("/allocation-cycles/" + as.cycle.String() + "/run").body; !strings.Contains(got, ui.FieldPeriod) || !strings.Contains(controlOf(t, got, "alloc-run-period"), `data-erp-pick="typed"`) {
		t.Errorf("a run without the lookup's permission: got %s, want the period typed and said so", got)
	}
}

// TestCostPlansUnderTheLookupAlone: a person who holds the lookup's
// permissions and no read of the accounts or the centers plans from the
// lists. The batch form's year and periods are drop-downs and its lines'
// cost center, profit center and account searches of the company's
// lists, found there with the ids the batch takes; the copy's, the
// file's, a version's and the lines' year are drop-downs; the lines'
// filters find a cost center, a profit center and an account through
// the lookup, one no longer chosen anew too, and ask the lines by their
// ids. A code that is no entry of its list says "Choose an entry from
// the list." and nothing is sent or listed. The records' own lists are
// never read.
func TestCostPlansUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	cs, b := newCostPlanStub(t)
	cs.perms.Store(append(lacking(costPlanPerms, permReadAccounts, permReadCenters), lookupPermissions...))
	var own atomic.Int32
	lcRefused(cs.st.routes, &own, "GET /v1/cost-centers", "GET /v1/profit-centers", "GET /v1/accounts")
	closed := uuid.New()
	cs.st.routes["GET /v1/lookups/"] = lcLists(t, map[string]uuid.UUID{"cost_center 1000": cs.center, "cost_center 3000": closed,
		"profit_center PC1": cs.profit, "account 520000": cs.account}).serve()
	company := "legal_entity_id=" + cs.company.String()
	form, version := "/plan-lines/new?"+company+"&plan_category_id="+cs.open.String(), "/plan-categories/"+cs.open.String()
	for what, tc := range map[string]struct {
		path     string
		controls map[string][]string
	}{
		"the batch form": {form, map[string][]string{"costplan-batch-year": {`<select`}, "costplan-line-1-line_period": {`<select`},
			"costplan-line-1-line_cost_center":   {`data-erp-pick="search"`, `hx-get="/lookups/cost-center?` + company + `"`},
			"costplan-line-1-line_profit_center": {`hx-get="/lookups/profit-center?` + company + `"`},
			"costplan-line-1-line_account":       {`hx-get="/lookups/account?` + company + `"`}}},
		"the copy":    {version + "/copy", map[string][]string{"costplan-copy-year": {`<select`, `hx-include="#costplan-copy-company"`}}},
		"the file":    {"/plan-lines/upload", map[string][]string{"costplan-upload-year": {`<select`}}},
		"a version":   {version, map[string][]string{"costplan-year": {`<select`}}},
		"the lines":   {"/plan-lines?" + company, map[string][]string{"costplan-lines-year": {`<select`}, "costplan-lines-cost": {`data-erp-pick="search"`}}},
		"a filter":    {"/plan-lines?" + company + "&cost_center=3000&profit_center=pc1&account=520000", nil},
		"an id as is": {"/plan-lines?" + company + "&cost_center=" + cs.center.String(), nil},
	} {
		r := b.get(tc.path)
		status(t, what, r, http.StatusOK)
		lcControls(t, what, r.body, tc.controls)
	}
	for what, id := range map[string]uuid.UUID{"cost_center_id": closed, "profit_center_id": cs.profit, "account_id": cs.account} {
		if !cs.queried(what, id.String()) {
			t.Errorf("a filter: got no lines asked by %s %s, want the entry the lookup found", what, id)
		}
	}
	r := b.get("/plan-lines?" + company + "&cost_center=9999")
	holds(t, "a filter's cost center the list does not hold", r.page(t).mainText(), "Choose an entry from the list.")

	send := func(center, profit, account string) response {
		sent := formValues(formTo(b.get(form).page(t), "/plan-lines/new"))
		for k, v := range map[string]string{"line_cost_center": center, "line_profit_center": profit, "line_account": account, "line_period": "1",
			"line_amount": "10"} {
			sent[k] = []string{v}
		}
		return b.do(http.MethodPost, "/plan-lines/new", sent)
	}
	status(t, "a batch of a cost center", send("1000", "", "520000"), http.StatusSeeOther)
	body, _ := cs.sent("applyPlanBatch")
	holds(t, "a batch of a cost center", body, `"cost_center_id":"`+cs.center.String(), `"account_id":"`+cs.account.String())
	status(t, "a batch of a profit center", send("", "PC1", "520000"), http.StatusSeeOther)
	body, _ = cs.sent("applyPlanBatch")
	holds(t, "a batch of a profit center", body, `"profit_center_id":"`+cs.profit.String())
	writes := cs.writes.Load()
	for what, r := range map[string]response{"a cost center no longer chosen": send("3000", "", "520000"),
		"a profit center the list does not hold": send("", "PC9", "520000"), "an account the list holds without an id": send("1000", "", "699000")} {
		status(t, what, r, http.StatusUnprocessableEntity)
		holds(t, what, r.page(t).mainText(), "Choose an entry from the list.")
	}
	if got := cs.writes.Load(); got != writes {
		t.Errorf("got %d more batches sent, want none of a code its list does not hold", got-writes)
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the accounts or the centers read %d times, want none: the lookup finds what was picked", n)
	}
}
