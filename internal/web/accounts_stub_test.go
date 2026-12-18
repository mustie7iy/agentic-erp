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

// companyPath is a company's page, as the companies' list links to it.
func companyPath(id uuid.UUID) string { return ui.CompanyPath(id.String()) }

// masterAuditJSON are a resource's audit fields.
func masterAuditJSON(id uuid.UUID) string {
	return fmt.Sprintf(`"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-11-02T23:30:00Z"`, id, uuid.NewString())
}

// masterAccountJSON is an account of the type, reconciliation kind and status,
// with settings in the companies.
func masterAccountJSON(id uuid.UUID, number, kind, status string, companies ...uuid.UUID) string {
	settings := make([]string, len(companies))
	for i, c := range companies {
		settings[i] = fmt.Sprintf(`{"legal_entity_id":%q,"is_posting_blocked":%v,"is_open_item_managed":%v,"determination_keys":[%s]}`, c, i == 0, i == 0,
			map[bool]string{true: `"BSX","WRX"`}[i == 0])
	}
	return fmt.Sprintf(`{%s,"chart_id":%q,"number":%q,"name":"Account %s","account_type":%q,"is_balance_sheet":%v,"reconciliation_kind":"none",
		"status":%q,"company_settings":[%s]}`, masterAuditJSON(id), uuid.NewString(), number, number, kind, kind == "asset", status, strings.Join(settings, ","))
}

// masterEntityJSON is a company of the code and status.
func masterEntityJSON(id uuid.UUID, code, status string) string {
	return fmt.Sprintf(`{%s,"code":%q,"name":"Acme %s","country_code":"AE","local_currency":"AED","fiscal_calendar_id":%q,"status":%q,"extensions":{}}`,
		masterAuditJSON(id), code, code, uuid.NewString(), status)
}

// masterRateJSON is an exchange rate of the type from EUR.
func masterRateJSON(kind, to, rate string) string {
	return fmt.Sprintf(`{"id":%q,"rate_type":%q,"from_currency":"EUR","to_currency":%q,"valid_from":"2026-03-01","rate":%q,"source":"ECB",
		"created_at":"2026-03-01T23:30:00Z","created_by":%q}`, uuid.NewString(), kind, to, rate, uuid.NewString())
}

// masterBalanceJSON is an account's totals of a period of 2026.
func masterBalanceJSON(company, ledger, account uuid.UUID, period int) string {
	return fmt.Sprintf(`{"ledger_id":%q,"legal_entity_id":%q,"account_id":%q,"fiscal_year":2026,"fiscal_period":%d,"currency":"EUR","debit":%s,"credit":%s,
		"debit_lc":%s,"credit_lc":%s,"debit_gc":%s,"credit_gc":%s,"updated_at":"2026-10-22T10:00:00Z"}`, ledger, company, account, period,
		moneyJSON("1284330.00"), moneyJSON("0.00"), moneyJSON("4716701.93"), moneyJSON("0.00"), moneyJSON("1.00"), moneyJSON("0.00"))
}

// masterLinks are the hrefs of the page's links.
func masterLinks(p page) []string {
	var out []string
	for _, a := range p.all("a", "") {
		out = append(out, attrOf(a, "href"))
	}
	return out
}

// masterLinked checks that the page links to each of wants.
func masterLinked(t *testing.T, what string, p page, wants ...string) {
	t.Helper()
	got := masterLinks(p)
	for _, want := range wants {
		found := false
		for _, href := range got {
			found = found || href == want
		}
		if !found {
			t.Errorf("%s: got links %q, want %q among them", what, got, want)
		}
	}
}

// TestAccountsStubbed: the chart of accounts and an account's page from
// a stub: a page of accounts with a next page that keeps the filters, in
// a type and a status the workspace does not know; the API asked for
// what the filters name; an account with its settings in a company the
// person sees and one they do not, its balances as the API returned
// them, each period linked to the account's entries, with a next page.
func TestAccountsStubbed(t *testing.T) {
	t.Parallel()
	company, other, ledger, account := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadAccounts, permReadEntries, permReadCompanies)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(uuid.New(), "1000", "active")+","+masterEntityJSON(company, "3000", "active")+`]}`),
		"GET /v1/legal-entities/" + company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Asia/Dubai"}`, company)),
		"GET /v1/ledgers": answer(200, `{"items":[`+ledgerJSON(ledger, "0L", true, company)+`]}`),
		"GET /v1/accounts": answer(200, `{"items":[`+masterAccountJSON(account, "113100", "asset", "active")+","+
			masterAccountJSON(uuid.New(), "900000", "memo", "draft")+`],"next_page_token":"a2"}`),
		"GET /v1/accounts/": answer(200, masterAccountJSON(account, "113100", "asset", "blocked", company, other)),
		"GET /v1/balances":  answer(200, `{"items":[`+masterBalanceJSON(company, ledger, account, 3)+`],"next_page_token":"b2"}`),
	}}
	_, b, _ := stubStack(t, st)
	l := b.get("/accounts?status=active&number=+113100+&legal_entity_id=" + company.String()).page(t)
	holds(t, "the list", l.mainText(), "Chart of accounts", "113100", "Account 113100", "Asset", "Balance sheet", "No subledger", "Active",
		"900000", "memo", "Profit and loss", "draft")
	masterLinked(t, "the list", l, accountPath(account),
		"/accounts?"+url.Values{"status": {"active"}, "number": {" 113100 "}, "legal_entity_id": {company.String()}, "page": {"a2"}}.Encode())
	asked := st.queries[len(st.queries)-1]
	for k, want := range map[string]string{"status": "active", "number": "113100", "legal_entity_id": company.String(), "order_by": "number", "page_size": "50"} {
		if got := asked.Get(k); got != want {
			t.Errorf("listAccounts %s: got %q, want %q", k, got, want)
		}
	}
	status(t, "the next page", b.get("/accounts?page=a2"), http.StatusOK)
	if got := st.queries[len(st.queries)-1].Get("page_token"); got != "a2" {
		t.Errorf("the next page's token: got %q, want %q", got, "a2")
	}

	p := b.get(accountPath(account)).page(t)
	holds(t, "the account", p.mainText(), "Account 113100", "Blocked", "Asset", "Balance sheet", "Last changed on 2026-11-02",
		"Acme 3000 Blocked Managed as open items BSX WRX", other.String()+" Allowed Not managed None",
		"Period 3 of 2026 EUR 1,284,330.00 EUR 0.00 EUR 4,716,701.93 EUR 0.00 EUR")
	entries := "/reports/trial-balance/entries?" + url.Values{"legal_entity_id": {company.String()}, "ledger_id": {ledger.String()}, "fiscal_year": {"2026"},
		"period": {"3"}, "account_id": {account.String()}}.Encode()
	masterLinked(t, "the account", p, entries, accountPath(account)+"?legal_entity_id="+company.String()+"&page=b2")
	asked = st.queries[len(st.queries)-1]
	for k, want := range map[string]string{"account_id": account.String(), "legal_entity_id": company.String(), "ledger_id": ledger.String(), "fiscal_year": "2026",
		"order_by": "fiscal_period"} {
		if got := asked.Get(k); got != want {
			t.Errorf("listBalances %s: got %q, want %q", k, got, want)
		}
	}
}

// TestAccountsRefusedAndInvalid: what the accounts' pages answer when a
// filter in the address is none, the person may not read entries or
// companies (no balances, and none asked for: without companies there is
// none to choose, the crawl's 400), or the API refuses, does not know the
// account or cannot answer.
func TestAccountsRefusedAndInvalid(t *testing.T) {
	t.Parallel()
	account, company := uuid.New(), uuid.New()
	path := accountPath(account)
	me := answer(200, meJSON(permReadAccounts, permReadEntries, permReadCompanies))
	entities := answer(200, `{"items":[`+masterEntityJSON(company, "3000", "active")+`]}`)
	one := answer(200, masterAccountJSON(account, "113100", "asset", "active"))
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		path   string
		status int
		holds  string
	}{
		"list: who am I, 401":          {map[string]http.HandlerFunc{"GET /v1/me": challenge}, "/accounts", http.StatusSeeOther, ""},
		"list: a company no id":        {map[string]http.HandlerFunc{"GET /v1/me": me}, "/accounts?legal_entity_id=x", http.StatusBadRequest, "A filter in the address is not valid."},
		"list: a number too long":      {map[string]http.HandlerFunc{"GET /v1/me": me}, "/accounts?number=12345678901", http.StatusBadRequest, "A filter in the address is not valid."},
		"list: refused":                {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts": forbidden}, "/accounts", http.StatusForbidden, "The accounts could not be shown"},
		"list: unavailable":            {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts": unavailable}, "/accounts", http.StatusServiceUnavailable, ""},
		"account: no id":               {map[string]http.HandlerFunc{"GET /v1/me": me}, "/accounts/x", http.StatusNotFound, ""},
		"account: who am I, 401":       {map[string]http.HandlerFunc{"GET /v1/me": challenge}, path, http.StatusSeeOther, ""},
		"account: unknown":             {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": answer(404, problemJSON(404, "request.not_found"))}, path, http.StatusNotFound, ""},
		"account: refused":             {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": forbidden}, path, http.StatusForbidden, "The account could not be shown"},
		"account: unavailable":         {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": unavailable}, path, http.StatusServiceUnavailable, ""},
		"account: no entries read":     {map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadAccounts)), "GET /v1/accounts/": one}, path, http.StatusOK, "No company you can see has settings for this account."},
		"balances: no companies' read": {map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadAccounts, permReadEntries)), "GET /v1/accounts/": one}, path, http.StatusOK, "No company you can see has settings for this account."},
		"balances: no company":         {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": answer(200, `{"items":[]}`)}, path, http.StatusBadRequest, "The balances could not be shown"},
		"balances: a year no year":     {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": entities}, path + "?fiscal_year=26", http.StatusUnprocessableEntity, "Enter the fiscal year as four digits"},
		"balances: a period none":      {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": entities}, path + "?fiscal_year=2026&period=99", http.StatusUnprocessableEntity, "Account 113100"},
		"balances: refused":            {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": entities, "GET /v1/balances": forbidden}, path + "?fiscal_year=2026", http.StatusForbidden, "The balances could not be shown"},
		"balances: unavailable":        {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": entities, "GET /v1/balances": unavailable}, path + "?fiscal_year=2026", http.StatusServiceUnavailable, ""},
		"balances: none, last page":    {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/accounts/": one, "GET /v1/legal-entities": entities, "GET /v1/balances": answer(200, `{"items":[]}`)}, path + "?fiscal_year=2026&page=b2", http.StatusOK, "The account has no postings in this company, ledger and year."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, &stubbed{routes: tc.routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.holds != "" {
				holds(t, name, r.page(t).mainText(), tc.holds)
			}
		})
	}
}

// TestRatesStubbed: the exchange rates from a stub: a rate is written
// with every digit the API returned, in a type the workspace does not
// know as it is; the API is asked for what the filters name, a currency
// typed in small letters in capitals; the next page keeps the filters
// and drops the notice of a rate just recorded; a person who may record
// rates is offered the form, one who may not is not.
func TestRatesStubbed(t *testing.T) {
	t.Parallel()
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadRates, permMaintainRates)),
		"GET /v1/principal-names": answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/exchange-rates": answer(200, `{"items":[`+masterRateJSON("average", "USD", "1.083400000000")+","+masterRateJSON("spot", "AED", "3.9786")+
			`],"next_page_token":"r2"}`),
	}
	st := &stubbed{routes: routes}
	_, b, _ := stubStack(t, st)
	l := b.get("/exchange-rates?rate_type=average&from_currency=eur&to_currency=+usd&valid_on=2026-03-10&done=recorded").page(t)
	holds(t, "the list", l.mainText(), "The exchange rate is recorded.", "Average EUR USD 2026-03-01 1.083400000000 ECB 2026-03-01", "spot EUR AED 2026-03-01 3.9786")
	masterLinked(t, "the list", l, "/exchange-rates/new", "/exchange-rates?"+url.Values{"rate_type": {"average"}, "from_currency": {"eur"}, "to_currency": {" usd"},
		"valid_on": {"2026-03-10"}, "page": {"r2"}}.Encode())
	asked := st.queries[len(st.queries)-2] // the names are asked for after the rates
	for k, want := range map[string]string{"rate_type": "average", "from_currency": "EUR", "to_currency": "USD", "valid_on": "2026-03-10",
		"order_by": "valid_from desc"} {
		if got := asked.Get(k); got != want {
			t.Errorf("listExchangeRates %s: got %q, want %q", k, got, want)
		}
	}
	status(t, "the next page", b.get("/exchange-rates?page=r2"), http.StatusOK)
	if got := st.queries[len(st.queries)-2].Get("page_token"); got != "r2" {
		t.Errorf("the next page's token: got %q, want %q", got, "r2")
	}
	wrong := b.get("/exchange-rates?from_currency=EURO&to_currency=1&valid_on=tomorrow")
	status(t, "filters that are none", wrong, http.StatusUnprocessableEntity)
	holds(t, "filters that are none", wrong.page(t).mainText(), "Enter the currency as three letters, for example EUR.", "Enter a date as year-month-day")

	routes["GET /v1/me"] = answer(200, meJSON(permReadRates))
	routes["GET /v1/exchange-rates"] = answer(200, `{"items":[]}`)
	reader := b.get("/exchange-rates").page(t)
	holds(t, "a reader's list", reader.mainText(), "No exchange rate matches these filters.")
	for _, href := range masterLinks(reader) {
		if href == "/exchange-rates/new" {
			t.Error("a reader's list: got the form offered, want none")
		}
	}
	barred := b.get("/exchange-rates/new")
	status(t, "a reader's form", barred, http.StatusForbidden)
	holds(t, "a reader's form", barred.page(t).mainText(), "You may read exchange rates but not record them.")
	if n := len(barred.page(t).all("form", "erp-form")); n != 0 {
		t.Errorf("a reader's form: got %d forms, want none", n)
	}
	routes["GET /v1/exchange-rates"] = answer(403, problemJSON(403, "identity.permission_missing"))
	refused := b.get("/exchange-rates")
	status(t, "the list refused", refused, http.StatusForbidden)
	holds(t, "the list refused", refused.page(t).mainText(), "The exchange rates could not be shown")
	routes["GET /v1/exchange-rates"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the list unavailable", b.get("/exchange-rates"), http.StatusServiceUnavailable)
}

// TestRateFormStubbed: the form that records a rate: it posts the CSRF
// token and its own idempotency key; what is wrong with what was typed
// is said by field and nothing is sent; a valid rate is sent as typed (a
// decimal string, never a number) under the form's key, and the person
// goes to the list of its pair and type; the API's refusal is explained
// on the form, which keeps what was sent.
func TestRateFormStubbed(t *testing.T) {
	t.Parallel()
	var sent, keys []string
	created := func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		keys, sent = append(keys, r.Header.Get("Idempotency-Key")), append(sent, string(body))
		w.Header().Set("ETag", `"1"`)
		w.Header().Set("Location", "/v1/exchange-rates/1")
		answer(201, masterRateJSON("average", "USD", "1.0834"))(w, r)
	}
	routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadRates, permMaintainRates)), "POST /v1/exchange-rates": created}
	_, b, token := stubStack(t, &stubbed{routes: routes})
	form := b.get("/exchange-rates/new").page(t).form("/exchange-rates/new")
	key := field(form, "idempotency_key")
	if field(form, "csrf_token") != token || uuid.Validate(key) != nil {
		t.Errorf("the form: got token %q and key %q, want the session's token and a fresh key", field(form, "csrf_token"), key)
	}
	good := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "rate_type": {"average"}, "from_currency": {" eur "}, "to_currency": {"USD"},
		"valid_from": {"2026-03-10"}, "rate": {" 1.083400000000 "}, "source": {" ECB "}}
	with := func(k, v string) url.Values {
		out := url.Values{}
		for name, vs := range good {
			out[name] = vs
		}
		out.Set(k, v)
		return out
	}

	status(t, "a key that is none", b.do(http.MethodPost, "/exchange-rates/new", with("idempotency_key", "x")), http.StatusBadRequest)
	wrong := b.do(http.MethodPost, "/exchange-rates/new", url.Values{"csrf_token": {token}, "idempotency_key": {key}, "from_currency": {"EURO"},
		"rate": {"1,08"}, "source": {strings.Repeat("é", 41)}})
	status(t, "what is wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "what is wrong", wrong.page(t).mainText(), "Choose a rate type.", "Enter the currency as three letters, for example EUR.",
		"Enter a date as year-month-day", "Enter the rate as a number with a point, for example 1.0834.", "Enter where the rate came from, in at most 40 characters.")
	if kept := field(wrong.page(t).form("/exchange-rates/new"), "rate"); kept != "1,08" {
		t.Errorf("what is wrong: got the rate kept as %q, want %q", kept, "1,08")
	}
	for name, rate := range map[string]string{"a float's exponent": "1e3", "no digits": "", "too many decimals": "1.0000000000001", "a leading zero": "01.5"} {
		status(t, name, b.do(http.MethodPost, "/exchange-rates/new", with("rate", rate)), http.StatusUnprocessableEntity)
	}
	if len(sent) != 0 {
		t.Fatalf("what is wrong: got %d rates sent, want none", len(sent))
	}

	done := b.do(http.MethodPost, "/exchange-rates/new", good)
	status(t, "a rate", done, http.StatusSeeOther)
	wantTo := "/exchange-rates?" + url.Values{"rate_type": {"average"}, "from_currency": {"EUR"}, "to_currency": {"USD"}, "done": {"recorded"}}.Encode()
	if done.location() != wantTo {
		t.Errorf("a rate: got sent to %q, want %q", done.location(), wantTo)
	}
	wantBody := `{"rate_type":"average","from_currency":"EUR","to_currency":"USD","valid_from":"2026-03-10","rate":"1.083400000000","source":"ECB"}`
	if len(sent) != 1 || sent[0] != wantBody || keys[0] != key {
		t.Errorf("a rate: got %q under keys %q, want %q under %q", sent, keys, wantBody, key)
	}

	routes["POST /v1/exchange-rates"] = answer(409, problemJSON(409, "ledger.exchange_rate_exists"))
	twice := b.do(http.MethodPost, "/exchange-rates/new", good)
	status(t, "the same rate twice", twice, http.StatusConflict)
	holds(t, "the same rate twice", twice.page(t).mainText(), "The rate was not recorded", "A rate of this type, currency pair and first day is already recorded.")
	again := twice.page(t).form("/exchange-rates/new")
	if field(again, "rate") != "1.083400000000" || field(again, "from_currency") != "EUR" || field(again, "idempotency_key") == key {
		t.Errorf("the same rate twice: got rate %q from %q under the old key %v, want what was sent under a fresh key", field(again, "rate"),
			field(again, "from_currency"), field(again, "idempotency_key") == key)
	}
	for code, want := range map[string]string{"ledger.invalid_rate": "The rate must be greater than zero.", "ledger.same_currency": "The two currencies of a rate must differ.",
		"ledger.unknown_currency": "One of the currencies is not a currency the ERP knows.", "ledger.unknown_rate_type": "The rate type is not one the ERP knows."} {
		routes["POST /v1/exchange-rates"] = answer(422, problemJSON(422, code))
		holds(t, code, b.do(http.MethodPost, "/exchange-rates/new", good).page(t).mainText(), want)
	}
	routes["POST /v1/exchange-rates"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, "/exchange-rates/new", good), http.StatusServiceUnavailable)
	routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I unavailable, sending", b.do(http.MethodPost, "/exchange-rates/new", good), http.StatusServiceUnavailable)
	status(t, "who am I unavailable, the form", b.get("/exchange-rates/new"), http.StatusServiceUnavailable)
	status(t, "who am I unavailable, the list", b.get("/exchange-rates"), http.StatusServiceUnavailable)
}

// TestCompaniesStubbed: the companies from a stub: a page by code with a
// next page that keeps the status, one in a status the workspace does
// not know; a company with its day in its time zone and the ledgers it
// keeps, the leading one first, and the way to its accounts; without
// the day (no active configuration) and without the permission to list
// ledgers, the page shows neither and is still the company's.
func TestCompaniesStubbed(t *testing.T) {
	company, leading, local := uuid.New(), uuid.New(), uuid.New()
	today := "GET /v1/legal-entities/" + company.String() + "/today"
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permReadCompanies, permReadAccounts)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(company, "3000", "active")+","+masterEntityJSON(uuid.New(), "4000", "dormant")+
			`],"next_page_token":"c2"}`),
		"GET /v1/legal-entities/": answer(200, masterEntityJSON(company, "3000", "inactive")),
		today:                     answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Asia/Dubai"}`, company)),
		"GET /v1/ledgers": answer(200, `{"items":[`+ledgerJSON(local, "2L", false, company)+","+ledgerJSON(uuid.New(), "3L", false)+","+
			ledgerJSON(leading, "0L", true, company)+`]}`),
	}
	st := &stubbed{routes: routes}
	_, b, _ := stubStack(t, st)
	l := b.get("/companies?status=active").page(t)
	holds(t, "the list", l.mainText(), "3000 Acme 3000 AE AED Active", "4000 Acme 4000 AE AED dormant")
	masterLinked(t, "the list", l, companyPath(company), "/companies?"+url.Values{"status": {"active"}, "page": {"c2"}}.Encode())
	asked := st.queries[len(st.queries)-1]
	for k, want := range map[string]string{"status": "active", "order_by": "code", "page_size": "50"} {
		if got := asked.Get(k); got != want {
			t.Errorf("listLegalEntities %s: got %q, want %q", k, got, want)
		}
	}
	status(t, "the next page", b.get("/companies?page=c2"), http.StatusOK)
	if got := st.queries[len(st.queries)-1].Get("page_token"); got != "c2" {
		t.Errorf("the next page's token: got %q, want %q", got, "c2")
	}

	p := b.get(companyPath(company)).page(t)
	holds(t, "the company", p.mainText(), "Company 3000", "Inactive", "Acme 3000", "Country AE", "Local currency AED", "Date today 2026-11-03", "Time zone Asia/Dubai",
		"Last changed on 2026-11-02", "0L Ledger 0L IFRS Leading ledger 2L Ledger 2L IFRS Parallel ledger")
	if strings.Contains(p.mainText(), "3L") {
		t.Error("the company: got a ledger it does not keep, want its own alone")
	}
	masterLinked(t, "the company", p, "/accounts?legal_entity_id="+company.String())

	routes["GET /v1/me"] = answer(200, meJSON(permReadCompanies))
	routes[today] = answer(409, problemJSON(409, "config.not_bootstrapped"))
	plain := b.get(companyPath(company)).page(t)
	holds(t, "a company without its day", plain.mainText(), "Company 3000", "Acme 3000")
	for _, not := range []string{"Date today", "Time zone", "Ledgers the company keeps", "Show the company's accounts"} {
		if strings.Contains(plain.mainText(), not) {
			t.Errorf("a company without its day: got %q, want none", not)
		}
	}

	for name, tc := range map[string]struct {
		route, path string
		answer      http.HandlerFunc
		status      int
		holds       string
	}{
		"list: refused":        {"GET /v1/legal-entities", "/companies", answer(403, problemJSON(403, "identity.permission_missing")), http.StatusForbidden, "The companies could not be shown"},
		"list: unavailable":    {"GET /v1/legal-entities", "/companies", answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
		"company: no id":       {"GET /v1/legal-entities/", "/companies/x", answer(200, "{}"), http.StatusNotFound, ""},
		"company: unknown":     {"GET /v1/legal-entities/", companyPath(company), answer(404, problemJSON(404, "request.not_found")), http.StatusNotFound, ""},
		"company: refused":     {"GET /v1/legal-entities/", companyPath(company), answer(403, problemJSON(403, "identity.permission_missing")), http.StatusForbidden, "The company could not be shown"},
		"company: unavailable": {"GET /v1/legal-entities/", companyPath(company), answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
		"list: who am I":       {"GET /v1/me", "/companies", answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
		"company: who am I":    {"GET /v1/me", companyPath(company), answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			was := routes[tc.route]
			routes[tc.route] = tc.answer
			defer func() { routes[tc.route] = was }()
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.holds != "" {
				holds(t, name, r.page(t).mainText(), tc.holds)
			}
		})
	}
}
