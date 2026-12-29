package web

import (
	"fmt"
	"io"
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

// TestIntOrdersUnderTheLookupAlone: a person who holds the lookup's
// permissions and no read of the cost centers works on internal orders
// from the lists. A new order's cost center is searched in its
// company's list and found there with the id the order takes, its type
// chosen from the company's; a rule's receiver likewise, and a
// transfer's order in the company's orders, one the list flags as not
// released too, since a budget moves to it all the same; a budget's
// years are drop-downs. A code that is no entry of its list, and a cost
// center no longer chosen, say "Choose an entry from the list." and
// nothing is sent. Neither the cost centers nor the orders are listed
// for a code.
func TestIntOrdersUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	id, company, other, center, made := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	reply := answer(201, `{"sending":`+intOrderChangeJSON(id, 3, "transfer_out", "")+`,"receiving":`+intOrderChangeJSON(other, 2, "transfer_in", "")+`}`)
	st := intOrderFormStub(id, company, other, center, append(lacking(intOrderAll, permReadCenters), lookupPermissions...), &sent, &reply)
	var own atomic.Int32
	lcRefused(st.routes, &own, "GET /v1/cost-centers", "GET /v1/internal-orders")
	lists := lcLists(t, map[string]uuid.UUID{"cost_center 2000": center, "cost_center 3000": uuid.New(), "internal_order IO-2": other})
	lists.lists["internal_order"][1].Inactive = gen.NewOptBool(true) // created, not released yet
	st.routes["GET /v1/lookups/"] = lists.serve()
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`)
	st.routes["POST /v1/internal-orders"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		sent = string(body)
		answer(201, intOrderJSON(made, company, "IO-9", "created", ""))(w, r)
	}
	_, b, _ := stubStack(t, st)
	path, of := intOrderPath(id), "?legal_entity_id="+company.String()
	for what, tc := range map[string]struct {
		path     string
		controls map[string][]string
	}{
		"a new order": {ui.NewInternalOrderPath + of, map[string][]string{"intorder-new-center": {`data-erp-pick="search"`},
			"intorder-new-type": {`<select`, `hx-include="#intorder-new-company"`}}},
		"a new order without its company": {ui.NewInternalOrderPath + "?legal_entity_id=x", map[string][]string{"intorder-new-type": {`<select`}}},
		"the budget":                      {path + "/" + ui.IntOrderBudget, map[string][]string{"intorder-year-1": {`<select`}}},
		"a change":                        {path + "/" + ui.IntOrderBudgetChange, map[string][]string{"intorder-budget-year": {`<select`}}},
		"a transfer": {path + "/" + ui.IntOrderTransfer, map[string][]string{
			"intorder-target": {`data-erp-pick="search"`, `hx-get="/lookups/internal-order` + of + `"`}}},
		"the rule": {path + "/" + ui.IntOrderRule, map[string][]string{"intorder-receiver": {`hx-get="/lookups/cost-center` + of + `"`}}},
	} {
		r := b.get(tc.path)
		status(t, what, r, http.StatusOK)
		lcControls(t, what, r.body, tc.controls)
	}
	holds(t, "a new order's types", b.get(ui.NewInternalOrderPath+of).body, `<option value="INV">INV Investment</option>`)
	holds(t, "the budget's years", b.get(path+"/"+ui.IntOrderBudget).body, `<option selected value="2026">`)
	moved := reply
	transfer, rule, fresh := path+"/"+ui.IntOrderTransfer, path+"/"+ui.IntOrderRule, ui.NewInternalOrderPath
	order := func(center, kind string) url.Values {
		return url.Values{"legal_entity_id": {company.String()}, "name": {"Trade fair"}, "cost_center": {center}, "order_type": {kind}}
	}
	for _, tc := range []struct {
		what, page, action string
		typed              url.Values
		sent               string
	}{
		{"a transfer to an order not released", transfer, transfer, url.Values{"receiving_order": {"io-2"}, "amount": {"500"}},
			`"receiving_internal_order_id":"` + other.String() + `"`},
		{"a rule's receiver", rule, rule, url.Values{"cost_center": {"2000"}}, `"receiver_cost_center_id":"` + center.String() + `"`},
		{"a new order of a type", fresh + of, fresh, order("2000", "inv"), `"order_type":"INV"`},
		{"a new order of no type", fresh + of, fresh, order("2000", ""), `"responsible_cost_center_id":"` + center.String() + `"`},
		{"a transfer to an order the list does not hold", transfer, transfer, url.Values{"receiving_order": {"IO-9"}, "amount": {"500"}}, ""},
		{"a rule's receiver no longer chosen", rule, rule, url.Values{"cost_center": {"3000"}}, ""},
		{"a new order of a cost center the list does not hold", fresh + of, fresh, order("9999", ""), ""},
		{"a new order of a type the list does not hold", fresh + of, fresh, order("2000", "FAIR"), ""},
	} {
		sent, reply = "", moved
		if tc.action == rule {
			reply = answer(200, intOrderRuleJSON(id, company, ""))
		}
		r := lcSend(t, b, tc.page, tc.action, tc.typed)
		if tc.sent != "" {
			status(t, tc.what, r, http.StatusSeeOther)
			holds(t, tc.what, sent, tc.sent)
			continue
		}
		status(t, tc.what, r, http.StatusUnprocessableEntity)
		holds(t, tc.what, r.page(t).mainText(), "Choose an entry from the list.")
		if sent != "" {
			t.Errorf("%s: got %s sent, want nothing", tc.what, sent)
		}
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the cost centers or the orders listed %d times, want none: the lookup finds what was picked", n)
	}
}

// TestIntOrderFiltersPickLists: the orders' list filters by a type
// chosen from the company's types, or with no company from those its
// companies hold, each once; a company's list the API refuses, and more
// companies than the lists are read for, leave the type typed; an
// order's page shows the costs of a year chosen from its company's.
func TestIntOrderFiltersPickLists(t *testing.T) {
	t.Parallel()
	id, company, second := uuid.New(), uuid.New(), uuid.New()
	st := intOrderPageStub(id, company, "released", append(slices.Clone(intOrderAll), lookupPermissions...), nil)
	st.routes["GET /v1/lookups/"] = lcLists(t, nil).serve()
	st.routes["GET /v1/internal-orders"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/cost-centers"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
		companyJSON(second, "3000", "Acme Ltd", "CA", "CAD")+`]}`)
	_, b, _ := stubStack(t, st)
	lcControls(t, "an order's year", b.get(intOrderPath(id)).body, map[string][]string{"intorder-year": {`<select`, `name="fiscal_year"`}})
	for what, path := range map[string]string{"every company's types": ui.InternalOrdersPath,
		"a company's types": ui.InternalOrdersPath + "?legal_entity_id=" + company.String() + "&order_type=inv"} {
		body := b.get(path).body
		if got := controlOf(t, body, "intorder-type"); !strings.Contains(got, "<select") || strings.Count(body, `value="INV"`) != 1 ||
			!strings.Contains(body, `value="OVH"`) {
			t.Errorf("%s: got %s, want the types to choose, each once", what, got)
		}
	}
	typed := func(what string) {
		t.Helper()
		if got := controlOf(t, b.get(ui.InternalOrdersPath).body, "intorder-type"); !strings.Contains(got, "<input") {
			t.Errorf("%s: got %s, want the type typed", what, got)
		}
	}
	st.routes["GET /v1/lookups/internal_order_type"] = answer(403, problemJSON(403, "identity.permission_missing"))
	typed("a company's types refused")
	delete(st.routes, "GET /v1/lookups/internal_order_type")
	many := make([]string, maxYearCompanies+1)
	for i := range many {
		many[i] = companyJSON(uuid.New(), fmt.Sprint(5000+i), fmt.Sprint("Company ", i), "CA", "CAD")
	}
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+strings.Join(many, ",")+`]}`)
	typed("more companies than the types are read for")
}

// TestSettlementsPickTheirPeriod: a person who reads the lists chooses a
// settlement's and a run's fiscal year and period from the company's; a
// year or a period sent that is none is still said on its field.
func TestSettlementsPickTheirPeriod(t *testing.T) {
	t.Parallel()
	x := newSettleStub()
	st := settleStubbed(t, x, append(slices.Clone(settlePermissions), lookupPermissions...)...)
	st.routes["GET /v1/lookups/"] = lcLists(t, nil).serve()
	_, b, token := stubStack(t, st)
	settle := ui.IntOrderSettlePath(x.order.String())
	lcControls(t, "a settlement", b.get(settle).body, map[string][]string{"settle-year": {`<select`}, "settle-period": {`<select`}})
	lcControls(t, "a run", b.get(ui.NewSettlementRunPath).body, map[string][]string{
		"settle-run-year": {`<select`, `hx-include="#settle-run-company"`}, "settle-run-period": {`<select`}})
	r := b.do(http.MethodPost, settle, settleForm(token, "fiscal_year", "x", "period", "99"))
	status(t, "a year that is none", r, http.StatusUnprocessableEntity)
	lcControls(t, "a year that is none", r.body, map[string][]string{"settle-year": {`<select`, `aria-invalid="true"`}})
}

// TestCoReportsUnderTheLookupAlone: a person who holds the lookup's
// permissions and no read of the accounts or the partners filters the
// Controlling reports from the lists: the year and the periods are
// chosen, an account and a customer found in the company's lists, one
// no longer chosen anew too, and the report asked by their ids. A code
// that is no entry of its list says "Choose an entry from the list."
// and the report is not asked for. The partners are never listed.
func TestCoReportsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	st := x.stub(t)
	st.routes["GET /v1/me"] = answer(200, meJSON(append(lacking(coReportPerms, permReadAccounts, permReadSuppliers), lookupPermissions...)...))
	var own atomic.Int32
	lcRefused(st.routes, &own, "GET /v1/business-partners")
	lists := lcLists(t, map[string]uuid.UUID{"account 520000": x.account, "customer BP100": x.customer})
	lists.lists["customer"][0].Inactive = gen.NewOptBool(true) // blocked for new documents; what was posted names it
	st.routes["GET /v1/lookups/"] = lists.serve()
	_, b, _ := stubStack(t, st)
	c := "legal_entity_id=" + x.company.String() + "&fiscal_year=2026&period_from=2&period_to=11"
	r := b.get("/center-balances?" + c + "&account=520000")
	status(t, "the balances of an account", r, http.StatusOK)
	lcControls(t, "the balances of an account", r.body, map[string][]string{"co-year": {`<select`}, "co-from": {`<select`}, "co-to": {`<select`},
		"co-account": {`data-erp-pick="search"`, `value="520000"`}})
	wantAsked(t, "the balances of an account", st.asked("fiscal_year"), map[string]string{"account_id": x.account.String()})
	r = b.get("/profitability?" + c + "&customer=bp100")
	status(t, "the profitability of a customer", r, http.StatusOK)
	lcControls(t, "the profitability of a customer", r.body, map[string][]string{"co-customer": {`data-erp-pick="search"`}})
	wantAsked(t, "the profitability of a customer", st.asked("fiscal_year"), map[string]string{"customer_id": x.customer.String()})
	for what, path := range map[string]string{"an account the list does not hold": "/center-balances?" + c + "&account=999999",
		"a customer the list does not hold": "/profitability?" + c + "&customer=BP9"} {
		r := b.get(path)
		status(t, what, r, http.StatusUnprocessableEntity)
		holds(t, what, r.page(t).mainText(), "Choose an entry from the list.")
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the partners listed %d times, want none: the lookup finds the customer", n)
	}
}

// TestCostCenterCategoriesPicked: a person who reads the lists chooses a
// cost center's category from the tenant's, on a new center's form and
// on a move's; one sent that the list does not hold says "Choose an
// entry from the list." and nothing is requested.
func TestCostCenterCategoriesPicked(t *testing.T) {
	t.Parallel()
	cs, b, token := newCenterStub(t)
	cs.perms.Store(append(slices.Clone(centerPerms), lookupPermissions...))
	cs.st.routes["GET /v1/lookups/"] = lcLists(t, nil).serve()
	fresh := func(category string) url.Values {
		return url.Values{"legal_entity_id": {cs.company.String()}, "code": {"cc-9"}, "name": {"Admin"}, "responsible": {"Jane"}, "category": {category},
			"valid_from": {"2026-11-03"}, "reason": {"New office"}}
	}
	move := func(category string) url.Values {
		return url.Values{"valid_from": {"2026-12-01"}, "profit_center_id": {"none"}, "category": {category}, "reason": {"r"}}
	}
	lcControls(t, "a new center", b.get("/cost-centers/new").body, map[string][]string{"center-category": {`<select`}})
	lcControls(t, "a move", b.get("/cost-centers/"+cs.active.String()+"/move").body, map[string][]string{"center-category": {`<select`}})
	status(t, "a new center of a category", centerPost(b, token, fresh("admin")), http.StatusSeeOther)
	holds(t, "a new center of a category", cs.body("createCostCenter"), `"category":"ADMIN"`)
	status(t, "a move to a category", centerSend(b, token, cs.active, "move", move("prod")), http.StatusSeeOther)
	holds(t, "a move to a category", cs.body("move"), `"category":"PROD"`)
	status(t, "a move that keeps the category", centerSend(b, token, cs.active, "move", move("")), http.StatusSeeOther)
	for what, r := range map[string]response{"a new center of a category the list does not hold": centerPost(b, token, fresh("SALES")),
		"a move to a category the list does not hold": centerSend(b, token, cs.active, "move", move("SALES"))} {
		status(t, what, r, http.StatusUnprocessableEntity)
		holds(t, what, r.page(t).mainText(), "Choose an entry from the list.")
	}
}
