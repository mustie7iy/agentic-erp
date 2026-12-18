package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

// cashMoney is an amount in the currency, as the API writes one.
func cashMoney(amount, currency string) string {
	return fmt.Sprintf(`{"amount":%q,"currency":%q}`, amount, currency)
}

// cashDayJSON is a day of the position in the currency that closes at
// closing, with a flow the workspace names and a late one of a source
// and certainty it does not know.
func cashDayJSON(currency, closing string) string {
	return fmt.Sprintf(`{"date":"2026-12-10","opening":%s,"flows":[{"source":"payable","certainty":"expected","late":false,"amount":%s,"count":2},
		{"source":"lottery","certainty":"hoped","late":true,"amount":%s,"count":1}],"closing":%s,"available":%s}`,
		cashMoney("1000.00", currency), cashMoney("-1250.50", currency), cashMoney("0.00", currency), cashMoney(closing, currency), cashMoney("4749.50", currency))
}

// positionJSON is a company's position: house bank MAIN in dirhams with a
// statement and a credit line, a dollar bank without a statement or a
// day, and the two currencies converted into dirhams without the dollar,
// which has no rate.
func positionJSON(company, bank uuid.UUID) string {
	return fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"Asia/Dubai","from":"2026-12-10","days":14,
		"banks":[{"house_bank_id":%q,"house_bank_code":"MAIN","code":"MAIN","account_last4":"4321","currency":"AED",
			"opening":{"balance":%s,"statement_date":"2026-12-09","stale":false,"gap":false},"credit_line":%s,"days":[%s]},
			{"house_bank_id":%q,"house_bank_code":"USD1","code":"USD1","account_last4":"0001","currency":"USD",
			"opening":{"balance":%s,"stale":true,"gap":true},"days":[]}],
		"currencies":[{"currency":"AED","days":[%s]},{"currency":"USD","days":[]}],
		"converted":{"currency":"AED","rates":[],"incomplete_currencies":["USD"],"days":[{"date":"2026-12-10","opening":%s,"closing":%s,"available":%s}]}}`,
		company, bank, cashMoney("1000.00", "AED"), cashMoney("5000.00", "AED"), cashDayJSON("AED", "-250.50"), uuid.New(), cashMoney("0.00", "USD"),
		cashDayJSON("AED", "-250.50"), cashMoney("1000.00", "AED"), cashMoney("-250.50", "AED"), cashMoney("4749.50", "AED"))
}

// plainPositionJSON is a position in the company's own currency alone,
// which the converted total only repeats.
func plainPositionJSON(company uuid.UUID) string {
	return fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"UTC","from":"2026-12-10","days":7,"banks":[],
		"currencies":[{"currency":"AED","days":[%s]}],
		"converted":{"currency":"AED","rates":[],"incomplete_currencies":[],"days":[{"date":"2026-12-10","opening":%s,"closing":%s,"available":%s}]}}`,
		company, cashDayJSON("AED", "1284330.99"), cashMoney("1000.00", "AED"), cashMoney("1284330.99", "AED"), cashMoney("1284330.99", "AED"))
}

// forecastJSON is a company's forecast in dirhams: a day that ends below
// zero and a week of a length the workspace does not know, whose figures
// name a third period the API's buckets do not hold; an item and what no
// rule classifies; blocked items and two orders dated by a fallback.
func forecastJSON(company uuid.UUID) string {
	m := func(amount string) string { return cashMoney(amount, "AED") }
	return fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"Asia/Dubai","min_certainty":"expected","include_blocked":true,
		"buckets":[{"grain":"day","start":"2026-12-10","end":"2026-12-10"},{"grain":"fortnight","start":"2026-12-11","end":"2026-12-24"}],
		"currencies":[{"currency":"AED","opening":{"amount":%s,"banks":1,"stale":true,"gap":false},
			"buckets":[{"start":"2026-12-10","flows":[],"total":%s,"closing":%s},{"start":"2026-12-11","flows":[],"total":%s,"closing":%s},
				{"start":"2026-12-25","flows":[],"total":%s,"closing":%s}],
			"total":%s,"beyond":{"amount":%s,"count":4},"blocked":{"amount":%s,"count":3},"blocked_receipts":{"amount":%s,"count":0},
			"items":[{"liquidity_item":"OPS","name":"Operating","level":0,"buckets":[],"total":%s,"beyond":%s,"flows":[]},
				{"level":0,"buckets":[],"total":%s,"beyond":%s,"flows":[]}]}],
		"term_exceptions":{"count":2,"sales_orders":[]}}`,
		company, m("1000.00"), m("-1250.50"), m("-250.50"), m("900.00"), m("649.50"), m("0.00"), m("649.50"),
		m("-350.50"), m("12.00"), m("-75.00"), m("0.00"), m("-350.50"), m("12.00"), m("0.00"), m("0.00"))
}

// flowsJSON is a page of the forecast's flows with a next page: a
// supplier's blocked payment, late and not counted, with a document the
// API listed, one of a kind the workspace does not know and three more
// it only counted; and a customer's receipt whose document the caller may not read.
func flowsJSON(company uuid.UUID) string {
	m := func(amount string) string { return cashMoney(amount, "AED") }
	u := uuid.NewString
	return fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"Asia/Dubai","currency":"AED","from":"2026-12-10","unclassified":false,
		"min_certainty":"planned","include_blocked":false,"total":%s,"count":51,"next_page_token":"p2",
		"items":[{"date":"2026-12-12","source":"payable_blocked","certainty":"hoped","late":true,"counted":false,"amount":%s,"share":%s,
			"supplier":{"id":%q,"number":"100482","name":"Gulf Star Retail"},"document_count":5,
			"documents":[{"kind":"journal_entry","id":%q,"number":"1900000001","amount":%s},{"kind":"voucher","id":%q,"amount":%s}]},
			{"date":"2026-12-13","source":"receivable","certainty":"expected","late":false,"counted":true,"amount":%s,"share":%s,
			"customer":{"id":%q,"number":"C-7","name":"Dune Trading"},"document_count":1,"documents":[]}]}`,
		company, m("238.00"), m("-119.00"), m("-59.50"), u(), u(), m("-100.00"), u(), m("-19.00"), m("238.00"), m("238.00"), u())
}

// cashStub is the API of a person who reads a company's cash: the
// company, its house bank MAIN (inactive, with its BIC), the position,
// the forecast and its flows.
func cashStub(company, bank uuid.UUID) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadCashPosition, permReadCashForecast, permReadCompanies, permReadStatements)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "3000", "Acme FZE", "AE", "AED")+`]}`),
		"GET /v1/house-banks": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"legal_entity_id":%q,"code":"MAIN","currency":"AED","account_last4":"4321",
			"bic":"EBILAEAD","status":"inactive"}]}`, bank, company)),
		"GET /v1/cash-position":            answer(200, positionJSON(company, bank)),
		"GET /v1/liquidity-forecast":       answer(200, forecastJSON(company)),
		"GET /v1/liquidity-forecast-flows": answer(200, flowsJSON(company)),
	}}
}

// asked is the query of the stub's last call that names the parameter.
func (st *stubbed) asked(param string) url.Values {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := len(st.queries) - 1; i >= 0; i-- {
		if st.queries[i].Has(param) {
			return st.queries[i]
		}
	}
	return url.Values{}
}

// TestCashStubbed: the cash position, the forecast and its flows show
// what the API returns, each amount as it wrote it and each currency
// alone; values the workspace does not know are shown as they are; a
// period and an item lead to their flows with the forecast's filters;
// each page asks the API for what its address says.
func TestCashStubbed(t *testing.T) {
	t.Parallel()
	company, bank := uuid.New(), uuid.New()
	st := cashStub(company, bank)
	_, b, _ := stubStack(t, st)
	c := company.String()

	pos := b.get("/cash").page(t)
	holds(t, "the position", pos.mainText(), "Cash position", "Read date 2026-12-10 Time zone Asia/Dubai", "Closing balance -250.50 AED at the end of 2026-12-10",
		"Every currency, converted -250.50 AED Without USD: no exchange rate",
		"MAIN •••• 4321 AED EBILAEAD 2026-12-09 Inactive 1,000.00 AED (250.50) AED 4,749.50 AED 5,000.00 AED",
		"USD1 •••• 0001 USD – – Statement out of date Statement missing 0.00 USD – – –",
		"2026-12-10 Supplier open items Expected 2 (1,250.50) AED", "2026-12-10 lottery hoped Late 1 0.00 AED", "No movement is expected in these days.")
	if got := st.asked("days"); got.Get("legal_entity_id") != c || got.Get("days") != "14" || got.Has("display_currency") {
		t.Errorf("the position's call: got %v, want the first company, 14 days and no display currency", got)
	}
	if got := pos.currentTab(); got != "/cash?legal_entity_id="+c {
		t.Errorf("current tab: got %q, want the position's", got)
	}

	fc := b.get("/cash/forecast?legal_entity_id=" + c + "&grain=week&to=2027-01-31&min_certainty=expected&include_blocked=true").page(t)
	flows := "/cash/forecast/flows?currency=AED&include_blocked=true&legal_entity_id=" + c + "&min_certainty=expected"
	holds(t, "the forecast", fc.mainText(), "Liquidity forecast", "Payment terms to correct 2 sales orders name a payment term that is not configured.",
		"Opening balance 1000.00 AED Statement out of date", "Net flows in the periods -350.50 AED", "After the last period 12.00 AED 4 flows",
		"Balance at period end in AED from 2026-12-10", "2026-12-10 2026-12-10 Day (1,250.50) AED (250.50) AED", "2026-12-11 2026-12-24 fortnight 900.00 AED 649.50 AED",
		"2026-12-25 – 0.00 AED 649.50 AED", "Blocked items Counted in the totals", "(75.00) AED 3 flows", "OPS Operating 0 (350.50) AED 12.00 AED",
		"Not classified – 0 0.00 AED 0.00 AED")
	if got := st.asked("grain"); got.Get("grain") != "week" || got.Get("to") != "2027-01-31" || got.Get("min_certainty") != "expected" ||
		got.Get("include_blocked") != "true" || got.Has("display_currency") {
		t.Errorf("the forecast's call: got %v, want the address's filters and no display currency", got)
	}
	links := map[string]bool{}
	for _, a := range fc.all("a", "") {
		links[attrOf(a, "href")] = true
	}
	for _, want := range []string{flows + "&from=2026-12-10&to=2026-12-10", flows + "&from=2026-12-25", flows + "&liquidity_item=OPS&to=2026-12-24",
		flows + "&to=2026-12-24&unclassified=true", "/cash?legal_entity_id=" + c} {
		if !links[sorted(want)] {
			t.Errorf("the forecast: no link to %s among %v", sorted(want), links)
		}
	}

	fl := b.get(flows + "&from=2026-12-10&to=2026-12-24&liquidity_item=OPS&unclassified=true&page=p1").page(t)
	holds(t, "the flows", fl.mainText(), "Forecast flows", "51 flows",
		"2026-12-12 Blocked supplier items hoped Late Not counted 100482 Gulf Star Retail Journal entry 1900000001 voucher – and 3 more (119.00) AED (59.50) AED",
		"2026-12-13 Customer open items Expected C-7 Dune Trading and 1 more 238.00 AED 238.00 AED", "Total of the shares counted 238.00 AED")
	got := st.asked("currency")
	for param, want := range map[string]string{"legal_entity_id": c, "currency": "AED", "from": "2026-12-10", "to": "2026-12-24", "liquidity_item": "OPS",
		"unclassified": "true", "min_certainty": "expected", "include_blocked": "true", "page_size": "50", "page_token": "p1"} {
		if got.Get(param) != want {
			t.Errorf("the flows' call, %s: got %q, want %q", param, got.Get(param), want)
		}
	}
	if next := nextPageOf(fl, 0); !strings.Contains(next, "page=p2") || !strings.Contains(next, "liquidity_item=OPS") {
		t.Errorf("next page: got %q, want the API's token with the filters kept", next)
	}
}

// sorted is the address with its query in the order the workspace writes
// one (by key).
func sorted(address string) string {
	path, query, _ := strings.Cut(address, "?")
	q, _ := url.ParseQuery(query) // the test's own addresses parse
	return path + "?" + q.Encode()
}

// TestCashPlain: a position in the company's own currency alone has no
// converted tile; house banks that cannot be read leave the accounts
// without their BIC; a person who reads the position alone has no tab to
// the forecast, and the forecast without periods chosen asks for none.
func TestCashPlain(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := cashStub(company, uuid.New())
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadCashPosition, permReadCompanies))
	st.routes["GET /v1/cash-position"] = answer(200, plainPositionJSON(company))
	st.routes["GET /v1/liquidity-forecast-flows"] = answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"UTC","currency":"AED",
		"from":"2026-12-10","unclassified":false,"min_certainty":"planned","include_blocked":false,"total":%s,"count":0,"items":[]}`, company, cashMoney("0.00", "AED")))
	_, b, _ := stubStack(t, st)
	pos := b.get("/cash?days=7").page(t)
	holds(t, "the position", pos.mainText(), "Closing balance 1284330.99 AED at the end of 2026-12-10", "The company has no house bank account.")
	if text := pos.mainText(); strings.Contains(text, "Every currency, converted") || strings.Contains(text, "Forecast") {
		t.Errorf("a position in one currency, read by a person without the forecast: got %q, want no converted tile and no tab", text)
	}
	if got := st.asked("days").Get("days"); got != "7" {
		t.Errorf("days asked: got %q, want 7", got)
	}
	b.get("/cash/forecast").page(t)
	if got := st.asked("legal_entity_id"); got.Has("grain") || got.Has("to") || got.Has("min_certainty") || got.Has("include_blocked") {
		t.Errorf("the forecast's call: got %v, want the company alone", got)
	}
	fl := b.get("/cash/forecast/flows").page(t)
	holds(t, "no flows", fl.mainText(), "0 flows", "No flow in this selection.")
	if got := st.asked("currency").Get("currency"); got != "AED" {
		t.Errorf("the flows' currency with none in the address: got %q, want the company's AED", got)
	}
	if strings.Contains(fl.mainText(), "Total of the shares counted") {
		t.Errorf("no flows: got a total in %q", fl.mainText())
	}
}

// TestCashRefused: a filter the workspace cannot read is said without
// asking the API; the API's refusal is said by its code in the page, the
// filters kept; a person who sees no company is told so; without a
// currency, in a company the person does not see (whose currency the
// workspace cannot tell), the flows' page offers its form.
func TestCashRefused(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	forbidden, unknown := answer(403, problemJSON(403, "identity.permission_missing")), answer(422, problemJSON(422, "cash.unknown_currency"))
	invalid := answer(422, problemJSON(422, "request.validation_failed"))
	for name, tc := range map[string]struct {
		route  string // the API route that answers otherwise
		answer http.HandlerFunc
		path   string
		status int
		want   string
		called bool // whether the page's own operation is asked
	}{
		"position: no company id":   {"", nil, "/cash?legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"position: days":            {"", nil, "/cash?days=40", 400, "A filter in the address is not valid.", false},
		"position: no days":         {"", nil, "/cash?days=x", 400, "A filter in the address is not valid.", false},
		"position: refused":         {"GET /v1/cash-position", forbidden, "/cash", 403, "The cash position could not be shown You do not have the permission this needs.", true},
		"position: no company":      {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/cash", 200, "No company to show", false},
		"forecast: no company id":   {"", nil, "/cash/forecast?legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"forecast: no date":         {"", nil, "/cash/forecast?grain=week&to=31.01.2027", 422, "Enter a date as year-month-day, for example 2026-03-10.", false},
		"forecast: refused":         {"GET /v1/liquidity-forecast", invalid, "/cash/forecast?grain=week", 422, "The forecast could not be shown A filter is not valid.", true},
		"forecast: no company":      {"GET /v1/legal-entities", forbidden, "/cash/forecast", 200, "No company to show", false},
		"flows: no currency":        {"", nil, "/cash/forecast/flows?legal_entity_id=" + uuid.NewString(), 200, "Choose a currency", false},
		"flows: no currency code":   {"", nil, "/cash/forecast/flows?currency=dirham", 422, "Enter a currency as three capital letters, for example AED.", false},
		"flows: no date":            {"", nil, "/cash/forecast/flows?currency=AED&from=x", 422, "Enter a date as year-month-day, for example 2026-03-10.", false},
		"flows: no end date":        {"", nil, "/cash/forecast/flows?currency=AED&to=x", 422, "Enter a date as year-month-day, for example 2026-03-10.", false},
		"flows: no company id":      {"", nil, "/cash/forecast/flows?currency=AED&legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"flows: unknown currency":   {"GET /v1/liquidity-forecast-flows", unknown, "/cash/forecast/flows?currency=XXX", 422, "The flows could not be shown The reference data does not know this currency.", true},
		"flows: no company":         {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/cash/forecast/flows?currency=AED", 200, "No company to show", false},
		"flows: refused":            {"GET /v1/liquidity-forecast-flows", forbidden, "/cash/forecast/flows?currency=AED", 403, "You do not have the permission this needs.", true},
		"position: another's refus": {"GET /v1/cash-position", answer(404, problemJSON(404, "request.not_found")), "/cash?legal_entity_id=" + uuid.NewString(), 404, "The cash position could not be shown", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := cashStub(company, uuid.New())
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			for _, route := range []string{"GET /v1/cash-position", "GET /v1/liquidity-forecast", "GET /v1/liquidity-forecast-flows"} {
				h := st.routes[route]
				st.routes[route] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.want)
			if got := calls.Load(); (got > 0) != tc.called {
				t.Errorf("the page's operation: got %d calls, want called %v", got, tc.called)
			}
		})
	}
}

// TestCashUnavailable: an API that cannot answer makes a cash page
// unavailable, never a half page; its 401 signs the person in again, back
// to the page.
func TestCashUnavailable(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for name, tc := range map[string]struct {
		route    string
		answer   http.HandlerFunc
		path     string
		status   int
		location string
	}{
		"position: who am I, 401": {"GET /v1/me", challenge, "/cash", http.StatusSeeOther, "return=%2Fcash"},
		"position: unavailable":   {"GET /v1/cash-position", unavailable, "/cash", http.StatusServiceUnavailable, ""},
		"forecast: who am I, 401": {"GET /v1/me", challenge, "/cash/forecast", http.StatusSeeOther, "return=%2Fcash%2Fforecast"},
		"forecast: rate limited":  {"GET /v1/liquidity-forecast", answer(429, problemJSON(429, "request.rate_limited")), "/cash/forecast", http.StatusServiceUnavailable, ""},
		"flows: who am I, 503":    {"GET /v1/me", unavailable, "/cash/forecast/flows?currency=AED", http.StatusServiceUnavailable, ""},
		"flows: unavailable":      {"GET /v1/liquidity-forecast-flows", unavailable, "/cash/forecast/flows?currency=AED", http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := cashStub(company, uuid.New())
			st.routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			if r.status != tc.status || !strings.HasSuffix(r.location(), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.location(), tc.status, tc.location)
			}
		})
	}
}
