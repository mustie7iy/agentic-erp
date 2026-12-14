package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// fixedAssetBody records what a stubbed write was sent (its
// Idempotency-Key, If-Match and body) and answers it.
func fixedAssetBody(sent *string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		*sent = r.Header.Get("Idempotency-Key") + " " + r.Header.Get("If-Match") + " " + string(body)
		h(w, r)
	}
}

// TestFixedAssetNewStubbed: the new asset's form from a stub, its company
// the only one the person sees (whose classes it offers); created, the
// asset's page, the class and the centers' codes in capitals and the
// centers looked up by their codes; what is wrong said before any call
// with the form's key kept; the API's refusal in the form's words with a
// fresh key; no form, and nothing read, for a person who may not create
// assets.
func TestFixedAssetNewStubbed(t *testing.T) {
	company, center, profit, made := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	created := fixedAssetBody(&sent, answer(201, fixedAssetJSON(made, company, center, uuid.New(), "planned")))
	profits := gen.ProfitCenterPage{Items: []gen.ProfitCenter{{ID: profit, Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, Code: "PC-1", Name: "Plant", Responsible: "x", Status: "active",
		LegalEntityIds: []uuid.UUID{company}, Periods: []gen.ProfitCenterPeriod{}}}}
	byCode := func(code string, found http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("code") {
			case code:
				found(w, r)
			case "CC-500", "PC-500":
				answer(500, problemJSON(500, "platform.internal"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		}
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(fixedAssetAll...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/asset-classes":  answer(200, fixedAssetClassesJSON),
		"GET /v1/cost-centers":   byCode("CC-100", answer(200, `{"items":[`+centerJSON(center, company, "CC-100")+`]}`)),
		"GET /v1/profit-centers": byCode("PC-1", answerOf(t, &profits)),
		"POST /v1/assets":        created,
	}}
	_, b, token := stubStack(t, st)
	r := b.get(ui.NewFixedAssetPath)
	status(t, "the form", r, http.StatusOK)
	if f := formTo(r.page(t), ui.NewFixedAssetPath); f == nil || field(f, "idempotency_key") == "" {
		t.Error("the form: got no form with a key")
	}
	holds(t, "the form", r.page(t).mainText(), "MACHINES Machinery")
	if got := st.asked("legal_entity_id"); got.Get("legal_entity_id") != company.String() {
		t.Errorf("listAssetClasses: got %v, want the company's classes", got)
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {company.String()}, "class_code": {"machines"},
			"description": {" Press "}, "cost_center": {"cc-100"}, "profit_center": {""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, ui.NewFixedAssetPath, form(nil))
	if done.status != http.StatusSeeOther || done.location() != fixedAssetPath(made)+"?done=created" {
		t.Errorf("created: got %d to %q, want the asset's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"cost_center_id":"`+center.String()+`"`, `"class_code":"MACHINES"`, `"description":"Press"`)
	sent = ""
	status(t, "by its profit center", b.do(http.MethodPost, ui.NewFixedAssetPath, form(url.Values{"cost_center": {""}, "profit_center": {"pc-1"}})),
		http.StatusSeeOther)
	holds(t, "by its profit center", sent, `"profit_center_id":"`+profit.String()+`"`)

	for _, tc := range []struct {
		name   string
		change url.Values
		says   string
	}{
		{"no company", url.Values{"legal_entity_id": {""}}, "Choose the asset's company."},
		{"a company no id", url.Values{"legal_entity_id": {"x"}}, "Choose one of the companies listed."},
		{"no class", url.Values{"class_code": {""}}, "Choose the asset's class."},
		{"no description", url.Values{"description": {" "}}, "Enter what the asset is."},
		{"a cost center none", url.Values{"cost_center": {"cc-9"}}, "The company has no cost center with this code."},
		{"a profit center none", url.Values{"profit_center": {"pc-9"}}, "The company has no profit center with this code."},
		{"a lookup that fails", url.Values{"profit_center": {"pc-500"}}, "could not be looked up just now"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = ""
			r := b.do(http.MethodPost, ui.NewFixedAssetPath, form(tc.change))
			status(t, tc.name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, tc.name, p.mainText(), tc.says)
			if got := field(formTo(p, ui.NewFixedAssetPath), "profit_center"); got != strings.ToUpper(tc.change.Get("profit_center")) {
				t.Errorf("%s: the profit center got %q, want what was typed kept, in capitals", tc.name, got)
			}
			if got := field(formTo(p, ui.NewFixedAssetPath), "idempotency_key"); got != key {
				t.Errorf("%s: got key %q, want the one sent, %q (nothing was sent under it)", tc.name, got, key)
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want nothing", tc.name, sent)
			}
		})
	}
	st.fixedAssetSet("POST /v1/assets", answer(422, problemJSON(422, "assets.class_not_in_company")))
	refused := b.do(http.MethodPost, ui.NewFixedAssetPath, form(nil))
	status(t, "a class the company does not use", refused, http.StatusUnprocessableEntity)
	holds(t, "a class the company does not use", refused.page(t).mainText(), "The asset was not created", "The company does not use this asset class")
	if got := field(formTo(refused.page(t), ui.NewFixedAssetPath), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	st.fixedAssetSet("POST /v1/assets", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "unavailable", b.do(http.MethodPost, ui.NewFixedAssetPath, form(nil)), http.StatusServiceUnavailable)
	status(t, "not the page's form", b.do(http.MethodPost, ui.NewFixedAssetPath, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)

	st.fixedAssetSet("GET /v1/me", answer(200, meJSON(permReadAssets)))
	st.mu.Lock()
	st.queries = nil
	st.mu.Unlock()
	for name, r := range map[string]response{"the form": b.get(ui.NewFixedAssetPath),
		"sent": b.do(http.MethodPost, ui.NewFixedAssetPath, url.Values{"csrf_token": {token}, "idempotency_key": {key}})} {
		status(t, "barred, "+name, r, http.StatusForbidden)
		if f := formTo(r.page(t), ui.NewFixedAssetPath); f != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
	if len(st.queries) != 2 {
		t.Errorf("barred: got %d calls, want who they are alone", len(st.queries))
	}
	st.fixedAssetSet("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", b.get(ui.NewFixedAssetPath), http.StatusServiceUnavailable)
	status(t, "who am I, unavailable, sent", b.do(http.MethodPost, ui.NewFixedAssetPath, url.Values{"csrf_token": {token}, "idempotency_key": {key}}),
		http.StatusServiceUnavailable)
}

// TestFixedAssetChangeStubbed: the asset's change form from a stub,
// holding the asset as it is (the start both ledgers do not share left
// empty); sent, only what was changed at the version the form was opened
// at (a description, a ledger's life from a period, a residual value, a
// start cleared); what is wrong said before any call with the key and
// the version kept; nothing changed; the API's refusal (terms in use) on
// the asset as it is now, with what was typed and a fresh key; no form
// for a person who may not change assets.
func TestFixedAssetChangeStubbed(t *testing.T) {
	id, company, center, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path, route := fixedAssetPath(id)+"/edit", "PATCH /v1/assets/"+id.String()
	st := fixedAssetPageStub(id, company, center, ledger, "active")
	var sent string
	st.routes[route] = fixedAssetBody(&sent, answer(200, fixedAssetJSON(id, company, center, ledger, "active")))
	_, b, token := stubStack(t, st)
	r := b.get(path)
	status(t, "the form", r, http.StatusOK)
	f := formTo(r.page(t), path)
	for name, want := range map[string]string{"description": "Press", "depreciation_start": "", "life_1": "120", "factor_2": "2.5", "residual_2": "100.00",
		"if_match": `"3"`} {
		if got := field(f, name); got != want {
			t.Errorf("the form's %s: got %q, want %q", name, got, want)
		}
	}
	holds(t, "the form", r.page(t).mainText(), "Ledger 2L, Local GAAP", "Depreciation is booked through 01/2026")
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "description": {"Press"}, "depreciation_start": {""},
			"method_1": {"straight_line"}, "life_1": {"120"}, "factor_1": {""}, "residual_1": {"0.00"}, "method_2": {"declining_balance"},
			"life_2": {"60"}, "factor_2": {"2.5"}, "residual_2": {"100.00"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, path, form(url.Values{"description": {"Press, hall 2"}, "life_2": {"48"}, "from_year_2": {"2026"}, "from_period_2": {"3"},
		"residual_1": {"50"}, "depreciation_start": {"2026-02-01"}}))
	if done.status != http.StatusSeeOther || done.location() != fixedAssetPath(id)+"?done=changed" {
		t.Errorf("changed: got %d to %q, want the asset's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"3"`, `"description":"Press, hall 2"`, `"depreciation_start":"2026-02-01"`,
		`"useful_life_months":48`, `"effective_from":{"fiscal_year":2026,"period":3}`, `"residual_value":{"amount":"50.00","currency":"EUR"}`)
	for _, unchanged := range []string{`"method"`, `"declining_factor"`} {
		if strings.Contains(sent, unchanged) {
			t.Errorf("what was sent: got %s in %s, want only what changed", unchanged, sent)
		}
	}
	for _, tc := range []struct {
		name   string
		change url.Values
		says   string
	}{
		{"nothing changed", nil, "Nothing differs from the asset as it is"},
		{"no description", url.Values{"description": {""}}, "Enter what the asset is."},
		{"a start that is no date", url.Values{"depreciation_start": {"x"}}, "Enter a date."},
		{"no method", url.Values{"method_1": {"x"}}, "Choose a method."},
		{"no life", url.Values{"life_1": {""}}, "Enter the useful life in months."},
		{"a life too long", url.Values{"life_1": {"1201"}}, "Enter a whole number of months from 1 to 1200."},
		{"a factor that is none", url.Values{"factor_2": {"-2"}}, "Enter a factor such as 2 or 2.5"},
		{"no residual value", url.Values{"residual_1": {""}}, "Enter the residual value, 0 for none."},
		{"a residual value with a cent too many", url.Values{"residual_1": {"1.001"}}, "Enter an amount without a sign"},
		{"a year without a period", url.Values{"from_year_2": {"2026"}}, "Enter both the fiscal year and the period, or neither."},
		{"a period without a year", url.Values{"from_period_2": {"3"}}, "Enter both the fiscal year and the period, or neither."},
		{"a period too late", url.Values{"from_year_2": {"2026"}, "from_period_2": {"17"}}, "Enter a period from 1 to 12."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = ""
			r := b.do(http.MethodPost, path, form(tc.change))
			status(t, tc.name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, tc.name, p.mainText(), tc.says)
			if f := formTo(p, path); field(f, "idempotency_key") != key || field(f, "if_match") != `"3"` {
				t.Errorf("%s: got key %q at %q, want the one sent at the version opened (nothing was sent under it)", tc.name, field(f, "idempotency_key"),
					field(f, "if_match"))
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want nothing", tc.name, sent)
			}
		})
	}
	sent = ""
	status(t, "a start cleared", b.do(http.MethodPost, path, form(url.Values{"depreciation_start": {""}, "description": {"Press 2"}})), http.StatusSeeOther)
	if strings.Contains(sent, "depreciation_start") {
		t.Errorf("a start the ledgers do not share, left empty: got %s, want no start sent", sent)
	}
	sent = ""
	status(t, "another method", b.do(http.MethodPost, path, form(url.Values{"method_1": {"declining_balance"}, "factor_1": {"2"}})), http.StatusSeeOther)
	holds(t, "another method", sent, `"method":"declining_balance"`, `"declining_factor":"2"`)
	st.fixedAssetSet(route, answer(409, problemJSON(409, "assets.terms_in_use")))
	st.fixedAssetSet("GET /v1/assets/"+id.String(), tagged(`"4"`, fixedAssetJSON(id, company, center, ledger, "active")))
	refused := b.do(http.MethodPost, path, form(url.Values{"life_2": {"48"}}))
	status(t, "terms in use", refused, http.StatusConflict)
	p := refused.page(t)
	holds(t, "terms in use", p.mainText(), "The asset was not changed", "enter the fiscal year and period the new terms apply from")
	if f := formTo(p, path); field(f, "idempotency_key") == key || field(f, "if_match") != `"4"` || field(f, "life_2") != "48" {
		t.Errorf("terms in use: got key %q at %q with life %q, want a fresh key at the version now with what was typed", field(f, "idempotency_key"),
			field(f, "if_match"), field(f, "life_2"))
	}
	var reads atomic.Int32
	asIs := tagged(`"4"`, fixedAssetJSON(id, company, center, ledger, "active"))
	st.fixedAssetSet("GET /v1/assets/"+id.String(), func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) > 1 {
			answer(503, problemJSON(503, "platform.unavailable"))(w, r)
			return
		}
		asIs(w, r)
	})
	status(t, "refused, the asset unread again", b.do(http.MethodPost, path, form(url.Values{"life_2": {"48"}})), http.StatusServiceUnavailable)
	st.fixedAssetSet("GET /v1/assets/"+id.String(), asIs)
	st.fixedAssetSet(route, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "unavailable", b.do(http.MethodPost, path, form(url.Values{"life_2": {"48"}})), http.StatusServiceUnavailable)
	status(t, "not the page's form", b.do(http.MethodPost, path, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	status(t, "an asset that is no id", b.get(ui.FixedAssetPath("x")+"/edit"), http.StatusNotFound)
	status(t, "an asset that is no id, sent", b.do(http.MethodPost, ui.FixedAssetPath("x")+"/edit", form(nil)), http.StatusNotFound)
	st.fixedAssetSet("GET /v1/assets/"+id.String(), answer(403, problemJSON(403, "identity.permission_missing")))
	holds(t, "the asset refused", b.get(path).page(t).mainText(), "The asset could not be shown")
	status(t, "the asset refused, sent", b.do(http.MethodPost, path, form(nil)), http.StatusForbidden)

	st.fixedAssetSet("GET /v1/me", answer(200, meJSON(permReadAssets)))
	for name, r := range map[string]response{"the form": b.get(path), "sent": b.do(http.MethodPost, path, form(nil))} {
		status(t, "barred, "+name, r, http.StatusForbidden)
		if f := formTo(r.page(t), path); f != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
	st.fixedAssetSet("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", b.get(path), http.StatusServiceUnavailable)
}
