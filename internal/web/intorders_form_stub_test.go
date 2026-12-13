package web

import (
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// intOrderFormStub is the API of a person with perms whose order IO-1
// has a full budget at version 2 and a rule at version 3; the company's
// order IO-2 and cost center CC-200 are known, IO-500 and CC-500 fail
// to be looked up; reply answers the writes, which sent records.
func intOrderFormStub(id, company, other, center uuid.UUID, perms []string, sent *string, reply *http.HandlerFunc) *stubbed {
	record := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		*sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
		(*reply)(w, r)
	}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(perms...)),
		"GET /v1/internal-orders/": intOrderParts(map[string]http.HandlerFunc{
			"/budget":          tagged(`"2"`, intOrderBudgetJSON(id, company, intOrderFullBudget)),
			"/settlement-rule": tagged(`"3"`, intOrderRuleJSON(id, company, `,"receiver_cost_center_code":"CC-200"`)),
		}),
		"GET /v1/internal-orders": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("code") {
			case "IO-2":
				answer(200, `{"items":[`+intOrderJSON(other, company, "IO-2", "released", "")+`]}`)(w, r)
			case "IO-500":
				answer(500, problemJSON(500, "platform.internal"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
		"GET /v1/cost-centers": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("code") {
			case "CC-200":
				answer(200, `{"items":[`+centerJSON(center, company, "CC-200")+`]}`)(w, r)
			case "CC-500":
				answer(500, problemJSON(500, "platform.internal"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
		"POST /v1/internal-orders/":  record,
		"PATCH /v1/internal-orders/": record,
		"PUT /v1/internal-orders/":   record,
	}}
}

// TestIntOrderFormsStubbed: an order's four forms from a stub: each
// opens with what it changes (the budget's amount, limits and years; the
// rule's receiver blank), sends at the version it read with its key and
// goes to the order's page, which says what was done; the budget's limits
// and years left empty are removed; a transfer's order and a rule's cost
// center are looked up by their codes.
func TestIntOrderFormsStubbed(t *testing.T) {
	id, company, other, center := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	reply := answer(200, "{}")
	st := intOrderFormStub(id, company, other, center, intOrderAll, &sent, &reply)
	_, b, token := stubStack(t, st)
	path := intOrderPath(id)
	r := b.get(path + "/" + ui.IntOrderBudget)
	status(t, "the budget's form", r, http.StatusOK)
	f := formTo(r.page(t), path+"/"+ui.IntOrderBudget)
	for name, want := range map[string]string{"amount": "20000.00", "warn_percent": "90", "refuse_percent": "105", "year_1": "2026",
		"budget_1": "12000.00", "year_2": "2027", "year_3": "", "if_match": `"2"`} {
		if got := field(f, name); got != want {
			t.Errorf("the budget's form %s: got %q, want %q", name, got, want)
		}
	}
	for _, segment := range []string{ui.IntOrderBudgetChange, ui.IntOrderTransfer, ui.IntOrderRule} {
		r := b.get(path + "/" + segment)
		status(t, segment, r, http.StatusOK)
		holds(t, segment, r.page(t).mainText(), "IO-1", "Trade fair")
	}

	key := uuid.NewString()
	for name, tc := range map[string]struct {
		segment string
		form    url.Values
		answer  http.HandlerFunc
		done    string
		sent    []string
	}{
		"the budget": {ui.IntOrderBudget, url.Values{"amount": {"21000.5"}, "warn_percent": {"80"}, "year_1": {"2026"}, "budget_1": {"12000"},
			"year_4": {"2028"}, "budget_4": {"100"}}, answer(200, intOrderBudgetJSON(id, company, "")), "budget",
			[]string{"/budget", `"2"`, `"budget":{"amount":"21000.50","currency":"EUR"}`, `"availability_control":{"warn_percent":80}`,
				`{"fiscal_year":2026,"budget":{"amount":"12000.00","currency":"EUR"}}`, `{"fiscal_year":2028,`}},
		"the budget's control and years removed": {ui.IntOrderBudget, url.Values{"amount": {"0"}}, answer(200, intOrderBudgetJSON(id, company, "")),
			"budget", []string{`"availability_control":null`, `"annual_budgets":[]`}},
		"a supplement": {ui.IntOrderBudgetChange, url.Values{"kind": {"supplement"}, "amount": {"2500"}, "budget_year": {"2026"}, "text": {" fair "}},
			answer(201, intOrderChangeJSON(id, 3, "supplement", "")), "changed",
			[]string{"/budget-changes", `"kind":"supplement"`, `"amount":"2500.00"`, `"fiscal_year":2026`, `"text":"fair"`}},
		"a transfer": {ui.IntOrderTransfer, url.Values{"receiving_order": {"io-2"}, "amount": {"500"}},
			answer(201, `{"sending":`+intOrderChangeJSON(id, 3, "transfer_out", "")+`,"receiving":`+intOrderChangeJSON(other, 2, "transfer_in", "")+`}`),
			"transferred", []string{"/budget-transfers", `"receiving_internal_order_id":"` + other.String() + `"`, `"amount":"500.00"`}},
		"the rule": {ui.IntOrderRule, url.Values{"cost_center": {"cc-200"}}, answer(200, intOrderRuleJSON(id, company, "")), "rule",
			[]string{"/settlement-rule", `"3"`, `"receiver_cost_center_id":"` + center.String() + `"`}},
	} {
		t.Run(name, func(t *testing.T) {
			reply = tc.answer
			v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"2"`}}
			if tc.segment == ui.IntOrderRule {
				v.Set("if_match", `"3"`)
			}
			for k, vs := range tc.form {
				v[k] = vs
			}
			r := b.do(http.MethodPost, path+"/"+tc.segment, v)
			if want := path + "?done=" + tc.done; r.status != http.StatusSeeOther || r.location() != want {
				t.Errorf("%s: got %d to %q, want %q", name, r.status, r.location(), want)
			}
			holds(t, name, sent, append(tc.sent, key)...)
		})
	}
}

// TestIntOrderFormsWrongStubbed: what is wrong on an order's forms said
// before any call, with what was typed kept; the API's refusals in the
// form's words at the version it was sent at; a person without the
// form's permission told so with 403, nothing read but who they are;
// the budget or the rule refused, gone or unavailable; a form that is
// not the page's; an order that is no id.
func TestIntOrderFormsWrongStubbed(t *testing.T) {
	id, company, other, center := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	reply := answer(503, problemJSON(503, "platform.unavailable"))
	st := intOrderFormStub(id, company, other, center, intOrderAll, &sent, &reply)
	_, b, token := stubStack(t, st)
	path := intOrderPath(id)
	send := func(segment string, form url.Values) response {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"1"`}}
		for k, vs := range form {
			v[k] = vs
		}
		return b.do(http.MethodPost, path+"/"+segment, v)
	}
	for name, tc := range map[string]struct {
		segment string
		form    url.Values
		says    string
		kept    map[string]string
	}{
		"no amount":              {ui.IntOrderBudget, url.Values{"amount": {""}}, "Enter the amount.", nil},
		"an amount that is none": {ui.IntOrderBudget, url.Values{"amount": {"-5"}}, "Enter an amount without a sign", map[string]string{"amount": "-5"}},
		"a limit that is none": {ui.IntOrderBudget, url.Values{"amount": {"5"}, "refuse_percent": {"0"}}, "Enter a whole percent from 1 to 999.",
			map[string]string{"refuse_percent": "0"}},
		"a year's line wrong": {ui.IntOrderBudget, url.Values{"amount": {"5"}, "year_1": {"20"}, "budget_1": {"x"}, "budget_2": {"3"}, "year_3": {"2026"}},
			"Correct the lines marked.", map[string]string{"year_1": "20", "budget_1": "x", "budget_2": "3", "year_3": "2026"}},
		"no kind":            {ui.IntOrderBudgetChange, url.Values{"amount": {"5"}, "budget_year": {"x"}}, "Choose a supplement or a return.", nil},
		"no receiving order": {ui.IntOrderTransfer, url.Values{"amount": {"5"}}, "Enter the code of the receiving order.", nil},
		"an order none has": {ui.IntOrderTransfer, url.Values{"amount": {"5"}, "receiving_order": {"io-9"}}, "no internal order with this code",
			map[string]string{"receiving_order": "IO-9"}},
		"an order not looked up": {ui.IntOrderTransfer, url.Values{"amount": {"5"}, "receiving_order": {"io-500"}}, "could not be looked up just now", nil},
		"no receiver":            {ui.IntOrderRule, nil, "Enter the code of the receiving cost center.", nil},
		"a receiver none has":    {ui.IntOrderRule, url.Values{"cost_center": {"cc-9"}}, "no cost center with this code", map[string]string{"cost_center": "CC-9"}},
	} {
		t.Run(name, func(t *testing.T) {
			sent = ""
			key := uuid.NewString()
			typed := url.Values{"idempotency_key": {key}}
			for k, vs := range tc.form {
				typed[k] = vs
			}
			r := send(tc.segment, typed)
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			f := formTo(p, path+"/"+tc.segment)
			if got := field(f, "idempotency_key"); got != key {
				t.Errorf("%s: got key %q, want the one sent, %q (nothing was sent under it)", name, got, key)
			}
			if got := field(f, "if_match"); got != `"1"` {
				t.Errorf("%s: If-Match got %q, want the version the form was sent at", name, got)
			}
			for k, want := range tc.kept {
				if got := field(f, k); got != want {
					t.Errorf("%s: %s got %q, want %q kept", name, k, got, want)
				}
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want nothing", name, sent)
			}
		})
	}

	for name, tc := range map[string]struct {
		segment string
		form    url.Values
		status  int
		code    string
		says    string
	}{
		"another version": {ui.IntOrderBudget, url.Values{"amount": {"5"}}, 412, "request.version_mismatch", "The budget was not set"},
		"a return too large": {ui.IntOrderBudgetChange, url.Values{"kind": {"return"}, "amount": {"5"}}, 422, "controlling.order_budget_return_too_large",
			"never goes below the order's actual costs"},
		"no budget there": {ui.IntOrderTransfer, url.Values{"amount": {"5"}, "receiving_order": {"io-2"}}, 422, "controlling.order_budget_missing",
			"The budget was not transferred"},
		"a receiver not valid": {ui.IntOrderRule, url.Values{"cost_center": {"cc-200"}}, 422, "controlling.settlement_rule_receiver_invalid",
			"The settlement rule was not set"},
	} {
		t.Run(name, func(t *testing.T) {
			reply = answer(tc.status, problemJSON(tc.status, tc.code))
			key := uuid.NewString()
			typed := url.Values{"idempotency_key": {key}}
			for k, vs := range tc.form {
				typed[k] = vs
			}
			r := send(tc.segment, typed)
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.says)
			if got := field(formTo(r.page(t), path+"/"+tc.segment), "idempotency_key"); got == key || got == "" {
				t.Errorf("%s: got key %q, want a fresh one (the API keeps its refusal under %q)", name, got, key)
			}
		})
	}
	reply = answer(503, problemJSON(503, "platform.unavailable"))
	for _, segment := range []string{ui.IntOrderBudget, ui.IntOrderRule} {
		status(t, segment+", unavailable", send(segment, url.Values{"amount": {"5"}, "cost_center": {"cc-200"}}), http.StatusServiceUnavailable)
		status(t, segment+", not the page's form", send(segment, url.Values{"if_match": {""}}), http.StatusBadRequest)
		status(t, segment+", an order that is no id", b.get(ui.InternalOrderPath("x")+"/"+segment), http.StatusNotFound)
		status(t, segment+", sent to an order that is no id", b.do(http.MethodPost, ui.InternalOrderPath("x")+"/"+segment,
			url.Values{"csrf_token": {token}}), http.StatusNotFound)
	}

	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for part, segment := range map[string]string{"/budget": ui.IntOrderBudget, "/settlement-rule": ui.IntOrderRule} {
		st.routes["GET /v1/internal-orders/"] = intOrderParts(map[string]http.HandlerFunc{part: refused})
		r := b.get(path + "/" + segment)
		status(t, segment+", refused", r, http.StatusForbidden)
		if !linked(r.page(t), ui.InternalOrdersPath) {
			t.Errorf("%s, refused: got no way back to the orders", segment)
		}
		status(t, segment+", refused, sent", send(segment, url.Values{"amount": {"5"}, "cost_center": {"cc-200"}}), http.StatusForbidden)
	}
	gone := 0
	st.routes["GET /v1/internal-orders/"] = func(w http.ResponseWriter, r *http.Request) {
		if gone++; gone == 1 {
			tagged(`"3"`, intOrderRuleJSON(id, company, ""))(w, r)
			return
		}
		answer(404, problemJSON(404, "request.not_found"))(w, r)
	}
	reply = answer(409, problemJSON(409, "controlling.internal_order_closed"))
	status(t, "refused, then gone", send(ui.IntOrderRule, url.Values{"cost_center": {"cc-200"}}), http.StatusNotFound)

	barred := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadIntOrders))}}
	_, bb, bt := stubStack(t, barred)
	for _, segment := range []string{ui.IntOrderBudget, ui.IntOrderBudgetChange, ui.IntOrderTransfer, ui.IntOrderRule} {
		for name, r := range map[string]response{"the form": bb.get(path + "/" + segment),
			"sent": bb.do(http.MethodPost, path+"/"+segment, url.Values{"csrf_token": {bt}, "idempotency_key": {uuid.NewString()}, "if_match": {`"1"`}})} {
			status(t, segment+", barred, "+name, r, http.StatusForbidden)
			if f := formTo(r.page(t), path+"/"+segment); f != nil {
				t.Errorf("%s, barred, %s: got a form, want none", segment, name)
			}
		}
	}
	if len(barred.queries) != 8 {
		t.Errorf("barred: got %d calls, want who they are alone", len(barred.queries))
	}
	barred.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", bb.get(path+"/"+ui.IntOrderBudget), http.StatusServiceUnavailable)
	status(t, "who am I, unavailable, sent", bb.do(http.MethodPost, path+"/"+ui.IntOrderBudget,
		url.Values{"csrf_token": {bt}, "idempotency_key": {uuid.NewString()}, "if_match": {`"1"`}}), http.StatusServiceUnavailable)
}
