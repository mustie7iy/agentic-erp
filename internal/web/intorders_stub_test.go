package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// eurJSON is an amount in euros as the API writes it.
func eurJSON(amount string) string { return fmt.Sprintf(`{"amount":%q,"currency":"EUR"}`, amount) }

// intOrderJSON is an internal order of the company in the status, at
// version 3, its responsible cost center CC-100 (extra: further fields,
// a leading comma each).
func intOrderJSON(id, company uuid.UUID, code, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"legal_entity_id":%q,"code":%q,"name":"Trade fair","responsible_cost_center_id":%q,"responsible_cost_center_code":"CC-100",
		"status":%q%s}`, id, uuid.New(), company, code, uuid.New(), status, extra)
}

// intOrderBudgetJSON is the budget of order IO-1, 1,500.00 EUR of
// actual costs at version 2 (extra: further fields, a leading comma
// each).
func intOrderBudgetJSON(id, company uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"internal_order_id":%q,"internal_order_code":"IO-1","internal_order_name":"Trade fair","legal_entity_id":%q,"version":2,
		"actual":%s,"exceeded":false%s}`, id, company, eurJSON("1500.00"), extra)
}

// intOrderFullBudget are the fields of a budget of 20,000.00 EUR with its
// control at 90 % and 105 %, its years 2026 and 2027.
var intOrderFullBudget = `,"budget":` + eurJSON("20000.00") + `,"original":` + eurJSON("18000.00") + `,"supplements":` + eurJSON("2500.00") +
	`,"returns":` + eurJSON("500.00") + `,"transfers_in":` + eurJSON("0.00") + `,"transfers_out":` + eurJSON("0.00") + `,"remaining":` +
	eurJSON("18500.00") + `,"consumed_percent":"7.50","availability_control":{"warn_percent":90,"refuse_percent":105},"availability":"within",
	"annual_budgets":[` + intOrderYearJSON(2026, "12000.00", `,"availability":"above_refusal","consumed_percent":"112.00"`) + `,` +
	intOrderYearJSON(2027, "8000.00", "") + `]`

// intOrderYearJSON is a year's budget of the amount, 1,500.00 EUR of it
// spent.
func intOrderYearJSON(year int, amount, extra string) string {
	z := eurJSON("0.00")
	return fmt.Sprintf(`{"fiscal_year":%d,"budget":%s,"original":%s,"supplements":%s,"returns":%s,"transfers_in":%s,"transfers_out":%s,
		"actual":%s,"remaining":%s,"exceeded":false%s}`, year, eurJSON(amount), eurJSON(amount), z, z, z, z, eurJSON("1500.00"), z, extra)
}

// intOrderRuleJSON is the settlement rule of order IO-1 at version 3
// (extra: its receiver, a leading comma).
func intOrderRuleJSON(id, company uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"internal_order_id":%q,"internal_order_code":"IO-1","internal_order_name":"Trade fair","legal_entity_id":%q,"version":3%s}`,
		id, company, extra)
}

// intOrderBalancesJSON is a page of the order's actual costs in 2026:
// 1,500.00 EUR on account 6100 in period 11 (extra: further fields).
func intOrderBalancesJSON(id, company uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"items":[{"account_id":%q,"account_number":"6100","account_name":"Marketing","fiscal_period":11,"debit":%s,"credit":%s,
		"balance":%s}],"internal_order_id":%q,"internal_order_code":"IO-1","internal_order_name":"Trade fair","legal_entity_id":%q,"fiscal_year":2026,
		"fiscal_period_from":1,"fiscal_period_to":12,"totals":{"debit":%s,"credit":%s,"balance":%s}%s}`, uuid.New(), eurJSON("1500.00"), eurJSON("0.00"),
		eurJSON("1500.00"), id, company, eurJSON("1500.00"), eurJSON("0.00"), eurJSON("1500.00"), extra)
}

// intOrderChangeJSON is a change of the order's budget of the kind
// (extra: further fields, a leading comma each).
func intOrderChangeJSON(id uuid.UUID, version int, kind, extra string) string {
	return fmt.Sprintf(`{"id":%q,"internal_order_id":%q,"version":%d,"kind":%q,"budget":%s,"change":%s,"created_at":"2026-10-22T10:00:00Z",
		"created_by":%q%s}`, uuid.New(), id, version, kind, eurJSON("20000.00"), eurJSON("2500.00"), uuid.New(), extra)
}

// intOrderParts answers what the API has below an order, by what follows
// its id: "" the order, "/budget", "/settlement-rule", "/budget-changes",
// ":release" and so on.
func intOrderParts(parts map[string]http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/v1/internal-orders/")
		if i := strings.IndexAny(rest, "/:"); i >= 0 {
			rest = rest[i:]
		} else {
			rest = ""
		}
		h, ok := parts[rest]
		if !ok {
			http.Error(w, "no stub for "+r.URL.Path, http.StatusTeapot)
			return
		}
		h(w, r)
	}
}

// intOrderAll are every permission the lane's pages look at.
var intOrderAll = []string{permReadIntOrders, permReadCompanies, permReadCenters, permIntOrderWrite, permIntOrderRelease, permSettlePost,
	permIntOrderBudget}

// TestIntOrdersStubbed: the internal orders' list from a stub: the
// released ones by default, by code, of a company and a cost center
// found by their filters, a code and a type asked in capitals, with a
// next page and a status the workspace does not know; every order's tab
// asks no status; the new order offered to a person who may create one;
// filters that are no ids; the list refused or unavailable.
func TestIntOrdersStubbed(t *testing.T) {
	t.Parallel()
	company, center, id := uuid.New(), uuid.New(), uuid.New()
	routes := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":             answer(200, meJSON(perms...)),
			"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/cost-centers":   answer(200, `{"items":[`+centerJSON(center, company, "CC-100")+`]}`),
			"GET /v1/internal-orders": answer(200, `{"items":[`+intOrderJSON(id, company, "IO-1", "released", `,"order_type":"FAIR"`)+`,`+
				intOrderJSON(uuid.New(), company, "IO-2", "archived", "")+`],"next_page_token":"t2"}`),
		}
	}
	st := &stubbed{routes: routes(intOrderAll...)}
	_, b, _ := stubStack(t, st)
	q := url.Values{"legal_entity_id": {company.String()}, "cost_center_id": {center.String()}, "code": {" io "}, "order_type": {"fair"}}
	r := b.get(ui.IntOrdersFor(q) + "&page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Internal orders", "New internal order", "IO-1 Trade fair Acme GmbH FAIR CC-100 Released", "archived")
	asked := st.asked("order_by")
	for name, want := range map[string]string{"legal_entity_id": company.String(), "responsible_cost_center_id": center.String(), "code": "IO",
		"order_type": "FAIR", "status": "released", "order_by": "code", "page_token": "t1", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listInternalOrders %s: got %q, want %q", name, got, want)
		}
	}
	for _, href := range []string{intOrderPath(id), ui.NewInternalOrderPath, ui.IntOrdersFor(with(q, "page", "t2"))} {
		if !linked(l, href) {
			t.Errorf("the list: got no link to %s", href)
		}
	}
	status(t, "every order", b.get(ui.IntOrdersFor(url.Values{"status": {ui.IntOrderStatusAll}})), http.StatusOK)
	if got := st.asked("order_by"); got.Has("status") {
		t.Errorf("every order: got status %q asked, want none", got.Get("status"))
	}

	for name, tc := range map[string]struct {
		path   string
		perms  []string
		route  string
		answer http.HandlerFunc
		status int
		says   string
		not    string
	}{
		"a company that is no id":     {"?legal_entity_id=x", intOrderAll, "", nil, 400, "A filter in the address is not valid.", ""},
		"a cost center that is no id": {"?cost_center_id=x", intOrderAll, "", nil, 400, "A filter in the address is not valid.", ""},
		"may only read":               {"", []string{permReadIntOrders}, "", nil, 200, "IO-1", "New internal order"},
		"the created ones":            {"?status=created", intOrderAll, "", nil, 200, "IO-1", ""},
		"the list refused": {"", intOrderAll, "GET /v1/internal-orders", answer(403, problemJSON(403, "identity.permission_missing")), 403,
			"The internal orders could not be shown", ""},
		"the list unavailable":  {"", intOrderAll, "GET /v1/internal-orders", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
		"who am I, unavailable": {"", intOrderAll, "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := routes(tc.perms...)
			if tc.route != "" {
				rs[tc.route] = tc.answer
			}
			_, b, _ := stubStack(t, &stubbed{routes: rs})
			r := b.get(ui.InternalOrdersPath + tc.path)
			status(t, name, r, tc.status)
			if tc.says == "" {
				return
			}
			got := r.page(t).mainText()
			holds(t, name, got, tc.says)
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Errorf("%s: got %q on the page, want it without", name, tc.not)
			}
		})
	}
}

// intOrderPageStub is the API of a person with perms, whose order is in
// the status with a full budget, a receiver, its costs and its changes;
// over replaces what follows the order's id.
func intOrderPageStub(id, company uuid.UUID, status string, perms []string, over map[string]http.HandlerFunc) *stubbed {
	parts := map[string]http.HandlerFunc{
		"":                 tagged(`"3"`, intOrderJSON(id, company, "IO-1", status, `,"order_type":"FAIR"`)),
		"/budget":          tagged(`"2"`, intOrderBudgetJSON(id, company, intOrderFullBudget)),
		"/settlement-rule": answer(200, intOrderRuleJSON(id, company, fmt.Sprintf(`,"receiver_cost_center_id":%q,"receiver_cost_center_code":"CC-200"`, uuid.New()))),
		"/budget-changes": answer(200, `{"items":[`+intOrderChangeJSON(id, 3, "transfer_out", fmt.Sprintf(`,"counterpart_internal_order_id":%q,
			"counterpart_internal_order_code":"IO-2","budget_before":%s,"text":"Stand moved"`, uuid.New(), eurJSON("22500.00")))+`,`+
			intOrderChangeJSON(id, 2, "supplement", `,"fiscal_year":2026`)+`],"next_page_token":"c2"}`),
	}
	for k, h := range over {
		parts[k] = h
	}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                      answer(200, meJSON(perms...)),
		"GET /v1/internal-orders/":        intOrderParts(parts),
		"GET /v1/internal-order-balances": answer(200, intOrderBalancesJSON(id, company, `,"next_page_token":"b2"`)),
	}}
}

// TestIntOrderStubbed: an order's page from a stub: created, for a
// person who may do everything (the release offered at the version
// read, the budget's and the rule's forms linked); released, for one who
// may settle (the close offered, the settlement linked); closed (no
// form); its budget, its years, its receiver, its costs and its changes
// each with their next page; the costs of the year asked; each part
// refused in its own place; the order not found, refused or unavailable.
func TestIntOrderStubbed(t *testing.T) {
	t.Parallel()
	id, company := uuid.New(), uuid.New()
	path := intOrderPath(id)
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for name, tc := range map[string]struct {
		status string
		perms  []string
		over   map[string]http.HandlerFunc
		code   int
		says   []string
		forms  []string
		links  []string
		not    []string
	}{
		"created": {"created", intOrderAll, nil, 200, []string{"IO-1", "Created", "Trade fair", "CC-100", "FAIR", "Release", "20,000.00 EUR",
			"18,000.00 EUR", "Warning at 90%, refusal at 105%", "Within the budget", "2026 12,000.00 EUR", "Above the refusal limit", "CC-200",
			"6100 Marketing 11 1,500.00 EUR", "Transfer out", "IO-2", "Stand moved", "22,500.00 EUR", "Supplement"},
			[]string{ui.IntOrderRelease}, []string{path + "/budget", path + "/budget-change", path + "/budget-transfer", path + "/settlement-rule",
				ui.IntOrderSettlementsPath(id.String()), path + "?balances_page=b2", path + "?changes_page=c2"}, []string{"Close the order"}},
		"released": {"released", intOrderAll, nil, 200, []string{"Released", "Close the order"}, []string{ui.IntOrderClose},
			[]string{ui.IntOrderSettlePath(id.String())}, []string{"Release the order"}},
		"closed": {"closed", intOrderAll, nil, 200, []string{"Closed"}, nil, []string{ui.IntOrderSettlementsPath(id.String())},
			[]string{"Set the budget", "Set the settlement rule", "Close the order"}},
		"may only read": {"created", []string{permReadIntOrders}, nil, 200, []string{"IO-1"}, nil, nil,
			[]string{"Set the budget", "Set the settlement rule", "Releases the order"}},
		"no budget, no rule": {"released", intOrderAll, map[string]http.HandlerFunc{"/budget": tagged(`"0"`, intOrderBudgetJSON(id, company, `,"availability_control":{"warn_percent":90}`)),
			"/settlement-rule": answer(200, intOrderRuleJSON(id, company, "")), "/budget-changes": answer(200, `{"items":[]}`)}, 200,
			[]string{"No budget is set for this order.", "The order has no settlement rule", "The budget has not changed yet."}, nil, nil, nil},
		"each part refused": {"created", intOrderAll, map[string]http.HandlerFunc{"/budget": refused, "/settlement-rule": refused,
			"/budget-changes": refused}, 200, []string{"IO-1", "The budget could not be shown", "The settlement rule could not be shown",
			"The budget's changes could not be shown"}, nil, nil, nil},
		"the order refused": {"created", intOrderAll, map[string]http.HandlerFunc{"": refused}, 403, []string{"The internal order could not be shown"},
			nil, []string{ui.InternalOrdersPath}, nil},
		"not found":           {"created", intOrderAll, map[string]http.HandlerFunc{"": answer(404, problemJSON(404, "request.not_found"))}, 404, nil, nil, nil, nil},
		"unavailable":         {"created", intOrderAll, map[string]http.HandlerFunc{"": answer(503, problemJSON(503, "platform.unavailable"))}, 503, nil, nil, nil, nil},
		"budget unavailable":  {"created", intOrderAll, map[string]http.HandlerFunc{"/budget": answer(503, problemJSON(503, "platform.unavailable"))}, 503, nil, nil, nil, nil},
		"rule unavailable":    {"created", intOrderAll, map[string]http.HandlerFunc{"/settlement-rule": answer(503, problemJSON(503, "platform.unavailable"))}, 503, nil, nil, nil, nil},
		"changes unavailable": {"created", intOrderAll, map[string]http.HandlerFunc{"/budget-changes": answer(503, problemJSON(503, "platform.unavailable"))}, 503, nil, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, intOrderPageStub(id, company, tc.status, tc.perms, tc.over))
			r := b.get(path + "?done=released")
			status(t, name, r, tc.code)
			if tc.says == nil {
				return
			}
			p := r.page(t)
			got := p.mainText()
			holds(t, name, got, tc.says...)
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("%s: got %q on the page, want it without", name, not)
				}
			}
			for _, verb := range tc.forms {
				f := formTo(p, path+"/"+verb)
				if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
					t.Errorf("%s: the %s form: got %v, want it at the version read with a key", name, verb, f)
				}
			}
			for _, href := range tc.links {
				if !linked(p, href) {
					t.Errorf("%s: got no link to %s", name, href)
				}
			}
			// The responsible cost center and the rule's receiver lead to
			// their pages for a person who may read cost centers.
			centers, want := strings.Count(p.raw, `href="`+ui.CostCentersPath+"/"), 0
			switch name {
			case "created":
				want = 2
			case "may only read":
				want = 0
			default:
				centers = want
			}
			if centers != want {
				t.Errorf("%s: got %d links to cost centers, want %d", name, centers, want)
			}
		})
	}

	st := intOrderPageStub(id, company, "created", intOrderAll, nil)
	_, b, _ := stubStack(t, st)
	r := b.get(path + "?fiscal_year=2025&balances_page=b1&done=released")
	holds(t, "the year asked", r.page(t).mainText(), "The order is released")
	if got := st.asked("fiscal_year"); got.Get("fiscal_year") != "2025" || got.Get("page_token") != "b1" || got.Get("internal_order_id") != id.String() {
		t.Errorf("listInternalOrderBalances: got %v, want the order's costs of 2025 from page b1", got)
	}
	st.routes["GET /v1/legal-entities/"+company.String()+"/today"] = answer(200,
		fmt.Sprintf(`{"legal_entity_id":%q,"date":"2031-01-01","time_zone":"Asia/Dubai"}`, company))
	b.get(path)
	if got := st.asked("fiscal_year"); got.Get("fiscal_year") != "2031" {
		t.Errorf("the default year: got %v, want the year of the company's date today, 2031", got)
	}
	wrong := b.get(path + "?fiscal_year=x")
	status(t, "a year that is none", wrong, http.StatusOK)
	holds(t, "a year that is none", wrong.page(t).mainText(), "Enter a year from 1900 to 2999.")
	st.routes["GET /v1/internal-order-balances"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "the costs refused", b.get(path).page(t).mainText(), "The actual costs could not be shown", "IO-1")
	st.routes["GET /v1/internal-order-balances"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the costs unavailable", b.get(path), http.StatusServiceUnavailable)
	status(t, "an order that is no id", b.get(ui.InternalOrderPath("x")), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.get(path), http.StatusServiceUnavailable)
}

// TestIntOrderActionsStubbed: the release and the close, each sent at
// the version the page read with its key: done, the page that says so;
// refused, the page drawn again with the refusal in its words (a close
// before the order is settled); unavailable; a form that is not the
// page's; an order that is no id.
func TestIntOrderActionsStubbed(t *testing.T) {
	id, company := uuid.New(), uuid.New()
	var sent string
	reply := answer(200, intOrderJSON(id, company, "IO-1", "released", ""))
	st := intOrderPageStub(id, company, "released", intOrderAll, nil)
	st.routes["POST /v1/internal-orders/"] = func(w http.ResponseWriter, r *http.Request) {
		sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key")
		reply(w, r)
	}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	send := func(verb string, more url.Values) response {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}}
		for k, vs := range more {
			v[k] = vs
		}
		return b.do(http.MethodPost, intOrderPath(id)+"/"+verb, v)
	}
	for verb, call := range map[string]string{ui.IntOrderRelease: ":release", ui.IntOrderClose: ":close"} {
		r := send(verb, nil)
		if want := intOrderPath(id) + "?done=" + map[string]string{ui.IntOrderRelease: "released", ui.IntOrderClose: "closed"}[verb]; r.status != http.StatusSeeOther ||
			r.location() != want {
			t.Errorf("%s: got %d to %q, want %q", verb, r.status, r.location(), want)
		}
		holds(t, verb, sent, call, `"3"`, key)
	}
	reply = answer(409, problemJSON(409, "controlling.internal_order_not_settled"))
	r := send(ui.IntOrderClose, nil)
	status(t, "not settled", r, http.StatusConflict)
	holds(t, "not settled", r.page(t).mainText(), "The order was not closed", "Settle it first", "IO-1")
	reply = answer(409, problemJSON(409, "controlling.internal_order_released"))
	holds(t, "released already", send(ui.IntOrderRelease, nil).page(t).mainText(), "The order was not released", "already released")
	reply = answer(503, problemJSON(503, "platform.unavailable"))
	for _, verb := range []string{ui.IntOrderRelease, ui.IntOrderClose} {
		status(t, verb+", unavailable", send(verb, nil), http.StatusServiceUnavailable)
		status(t, verb+", not the page's form", send(verb, url.Values{"if_match": {""}}), http.StatusBadRequest)
		status(t, verb+", an order that is no id", b.do(http.MethodPost, ui.InternalOrderPath("x")+"/"+verb, url.Values{"csrf_token": {token}}),
			http.StatusNotFound)
	}
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", send(ui.IntOrderRelease, nil), http.StatusServiceUnavailable)
}

// TestIntOrderNewStubbed: the new order's form from a stub, its company
// the only one the person sees, or the one the address names; created,
// the order's page, the codes sent in capitals and the cost center
// looked up by its code; what is wrong said before any call with what
// was typed kept; the API's refusal in the form's words; no form, and
// nothing read, for a person who may not create orders.
func TestIntOrderNewStubbed(t *testing.T) {
	company, center, made := uuid.New(), uuid.New(), uuid.New()
	var sent string
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(intOrderAll...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/cost-centers": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("code") {
			case "CC-100":
				answer(200, `{"items":[`+centerJSON(center, company, "CC-100")+`]}`)(w, r)
			case "CC-500":
				answer(500, problemJSON(500, "platform.internal"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
		"POST /v1/internal-orders": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub
			sent = r.Header.Get("Idempotency-Key") + " " + string(body)
			answer(201, intOrderJSON(made, company, "IO-9", "created", ""))(w, r)
		},
	}}
	_, b, token := stubStack(t, st)
	for _, path := range []string{ui.NewInternalOrderPath, ui.NewInternalOrderPath + "?legal_entity_id=" + company.String()} {
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		if f := formTo(r.page(t), ui.NewInternalOrderPath); f == nil || field(f, "idempotency_key") == "" {
			t.Errorf("%s: got no form with a key", path)
		}
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {company.String()}, "name": {" Trade fair "},
			"cost_center": {"cc-100"}, "order_type": {"fair"}, "code": {"io-9"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, ui.NewInternalOrderPath, form(nil))
	if done.status != http.StatusSeeOther || done.location() != intOrderPath(made)+"?done=created" {
		t.Errorf("created: got %d to %q, want the order's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"responsible_cost_center_id":"`+center.String()+`"`, `"order_type":"FAIR"`, `"code":"IO-9"`,
		`"name":"Trade fair"`)

	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no company":          {url.Values{"legal_entity_id": {""}}, "Choose the order's company."},
		"a company no id":     {url.Values{"legal_entity_id": {"x"}}, "Choose one of the companies listed."},
		"no name":             {url.Values{"name": {" "}}, "Enter the order's name."},
		"no cost center":      {url.Values{"cost_center": {""}}, "Enter the code of the responsible cost center."},
		"a cost center none":  {url.Values{"cost_center": {"cc-9"}}, "The company has no cost center with this code."},
		"a lookup that fails": {url.Values{"cost_center": {"cc-500"}}, "could not be looked up just now"},
	} {
		t.Run(name, func(t *testing.T) {
			sent = ""
			r := b.do(http.MethodPost, ui.NewInternalOrderPath, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			if got := field(formTo(p, ui.NewInternalOrderPath), "order_type"); got != "FAIR" {
				t.Errorf("%s: the type got %q, want FAIR kept", name, got)
			}
			if got := field(formTo(p, ui.NewInternalOrderPath), "idempotency_key"); got != key {
				t.Errorf("%s: got key %q, want the one sent, %q (nothing was sent under it)", name, got, key)
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want nothing", name, sent)
			}
		})
	}
	st.routes["POST /v1/internal-orders"] = answer(409, problemJSON(409, "controlling.internal_order_exists"))
	refused := b.do(http.MethodPost, ui.NewInternalOrderPath, form(nil))
	status(t, "a code taken", refused, http.StatusConflict)
	holds(t, "a code taken", refused.page(t).mainText(), "The internal order was not created", "already has an internal order with this code")
	if got := field(formTo(refused.page(t), ui.NewInternalOrderPath), "idempotency_key"); got == key || got == "" {
		t.Errorf("a code taken: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	st.routes["POST /v1/internal-orders"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, ui.NewInternalOrderPath, form(nil)), http.StatusServiceUnavailable)
	status(t, "not the page's form", b.do(http.MethodPost, ui.NewInternalOrderPath, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)

	barred := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadIntOrders))}}
	_, bb, bt := stubStack(t, barred)
	for name, r := range map[string]response{"the form": bb.get(ui.NewInternalOrderPath),
		"sent": bb.do(http.MethodPost, ui.NewInternalOrderPath, url.Values{"csrf_token": {bt}, "idempotency_key": {key}})} {
		status(t, "barred, "+name, r, http.StatusForbidden)
		if f := formTo(r.page(t), ui.NewInternalOrderPath); f != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
	if len(barred.queries) != 2 {
		t.Errorf("barred: got %d calls, want who they are alone", len(barred.queries))
	}
	barred.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", bb.get(ui.NewInternalOrderPath), http.StatusServiceUnavailable)
	status(t, "who am I, unavailable, sent", bb.do(http.MethodPost, ui.NewInternalOrderPath, url.Values{"csrf_token": {bt}, "idempotency_key": {key}}),
		http.StatusServiceUnavailable)
}
