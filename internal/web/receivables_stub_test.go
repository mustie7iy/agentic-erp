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

// agingBucketsJSON are an aging row's buckets, the API's three days of 30,
// 60 and 90 besides not due and no due date: the 1 to 30 days' a credit,
// below zero, and a bucket the workspace does not know.
func agingBucketsJSON(notDue, overdue string) string {
	m := func(a string) string { return cashMoney(a, "EUR") }
	return fmt.Sprintf(`[{"bucket":"not_due","item_count":1,"amount":%s},{"bucket":"overdue","days_from":1,"days_to":30,"item_count":1,"amount":%s},
		{"bucket":"overdue","days_from":31,"item_count":0,"amount":%s},{"bucket":"disputed","item_count":0,"amount":%s}]`, m(notDue), m(overdue), m("0.00"), m("0.00"))
}

// agingJSON is company 2000's aging on 2026-12-10, a page of customers or,
// grouped, of profit centers (one of them the items without any), with a
// next page when next is set.
func agingJSON(company, customer uuid.UUID, groupBy, next string) string {
	rows := fmt.Sprintf(`"items":[{"customer_id":%q,"customer_number":"BP100042","customer_name":"Northwind Traders","item_count":2,"amount":%s,"buckets":%s}]`,
		customer, cashMoney("80.00", "EUR"), agingBucketsJSON("100.00", "-20.00"))
	if groupBy != "customer" {
		rows = fmt.Sprintf(`"items":[],"groups":[{"customer_count":1,"item_count":1,"amount":%s,"buckets":%s},
			{"profit_center_id":%q,"profit_center_code":"PC-NORTH","profit_center_name":"North","customer_count":1,"item_count":1,"amount":%s,"buckets":%s}]`,
			cashMoney("-20.00", "EUR"), agingBucketsJSON("0.00", "-20.00"), uuid.New(), cashMoney("100.00", "EUR"), agingBucketsJSON("100.00", "0.00"))
	}
	tail := ""
	if next != "" {
		tail = fmt.Sprintf(`,"next_page_token":%q`, next)
	}
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","key_date":"2026-12-10","open_on":"now",
		"aging_basis":"net_due_date","group_by":%q,"currency":"EUR","aging_days":[30],
		"totals":{"customer_count":1,"item_count":2,"amount":%s,"buckets":%s},%s%s}`,
		company, groupBy, cashMoney("80.00", "EUR"), agingBucketsJSON("100.00", "-20.00"), rows, tail)
}

// customerStatementJSON is the statement of customer BP100042 in company 2000
// over 2026: in euros an open invoice and a payment that cleared an
// earlier one, and the line of a clearing across currencies in dollars.
func customerStatementJSON(company, customer uuid.UUID, next string) string {
	m := cashMoney
	u := uuid.NewString
	tail := ""
	if next != "" {
		tail = fmt.Sprintf(`,"next_page_token":%q`, next)
	}
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","customer_id":%q,"customer_number":"BP100042",
		"customer_name":"Northwind Traders","from":"2026-01-01","to":"2026-12-10","currency":"EUR",
		"balances":[{"currency":"EUR","opening":%s,"opening_lc":%s,"debits":%s,"debits_lc":%s,"credits":%s,"credits_lc":%s,"closing":%s,"closing_lc":%s,
			"line_count":2},
			{"currency":"USD","opening":%s,"opening_lc":%s,"debits":%s,"debits_lc":%s,"credits":%s,"credits_lc":%s,"closing":%s,"closing_lc":%s,"line_count":1}],
		"items":[{"kind":"item","posting_date":"2026-03-12","document_date":"2026-03-12","document_type":"DR","fiscal_year":2026,"journal_entry_id":%q,
			"journal_entry_number":"100000","line_no":1,"reference":"INV-77","amount":%s,"amount_lc":%s,"open":true,"net_due_date":"2026-04-11"},
			{"kind":"item","posting_date":"2026-03-20","document_date":"2026-03-20","document_type":"DZ","fiscal_year":2026,"journal_entry_id":%q,
			"journal_entry_number":"100001","line_no":2,"amount":%s,"amount_lc":%s,"open":false,"cleared_on":"2026-03-20",
			"clearing_journal_entry_year":2026,"clearing_journal_entry_id":%q,"clearing_journal_entry_number":"100001"},
			{"kind":"clearing","posting_date":"2026-04-02","document_type":"DZ","fiscal_year":2026,"journal_entry_id":%q,"journal_entry_number":"100009",
			"amount":%s,"amount_lc":%s,"open":false}]%s}`,
		company, customer,
		m("40.00", "EUR"), m("40.00", "EUR"), m("100.00", "EUR"), m("100.00", "EUR"), m("-40.00", "EUR"), m("-40.00", "EUR"), m("100.00", "EUR"), m("100.00", "EUR"),
		m("10.00", "USD"), m("9.00", "EUR"), m("0.00", "USD"), m("0.00", "EUR"), m("-10.00", "USD"), m("-9.00", "EUR"), m("0.00", "USD"), m("0.00", "EUR"),
		u(), m("100.00", "EUR"), m("100.00", "EUR"), u(), m("-40.00", "EUR"), m("-40.00", "EUR"), u(), u(), m("-10.00", "USD"), m("-9.00", "EUR"), tail)
}

// receivablesStub is the API of a person who reads company 2000's
// receivables, its entries and its customers: the company on 2026-12-10,
// the aging (JSON, or CSV in two pages), the customer BP100042 by number
// and its statement.
func receivablesStub(company, customer uuid.UUID) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadReceivables, permReadCompanies, permReadSuppliers, permReadEntries)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-12-10","time_zone":"Europe/Berlin"}`, company)),
		"GET /v1/receivables-aging": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("format") == "csv" {
				agingCSV(w, q.Get("page_token"))
				return
			}
			answer(200, agingJSON(company, customer, q.Get("group_by")+map[bool]string{true: "customer"}[q.Get("group_by") == ""], "t2"))(w, r)
		},
		"GET /v1/business-partners":          answer(200, `{"items":[`+partnerJSON(customer, "BP100042", "Northwind Traders")+`]}`),
		"GET /v1/customer-account-statement": answer(200, customerStatementJSON(company, customer, "s2")),
	}}
}

// agingCSV is a page of the aging as the API writes it in CSV: the first
// with the byte order mark, the header and a customer, the second the
// header again, a customer and the totals.
func agingCSV(w http.ResponseWriter, token string) {
	w.Header().Set("Content-Type", "text/csv")
	header := "row,id,code,name,currency,customer_count,item_count,amount,not_due\n"
	body := "\ufeff" + header + "customer,1,BP1,\"North, wind\",EUR,1,1,10.00,10.00\n"
	if token == "" {
		w.Header().Set("Next-Page-Token", "c2")
	} else {
		body = header + "customer,2,BP2,'=Contoso,EUR,1,1,5.00,5.00\ntotal,,,,EUR,2,2,15.00,15.00\n"
	}
	_, _ = w.Write([]byte(body)) // a test's own stub
}

// inputValue is the value of the page's input of the name, "" for none.
func inputValue(p page, name string) string {
	for _, n := range p.all("input", "") {
		if attrOf(n, "name") == name {
			return attrOf(n, "value")
		}
	}
	return ""
}

// TestReceivablesAgingStubbed: the aging shows what the API returns, each
// amount as it wrote it, a bucket by its days or by the API's own word,
// the totals of every page in the foot; a customer leads to its statement
// up to the key date, the page to the next one and to the download with
// the filters; the API is asked for what the address says.
func TestReceivablesAgingStubbed(t *testing.T) {
	t.Parallel()
	company, customer := uuid.New(), uuid.New()
	st := receivablesStub(company, customer)
	_, b, _ := stubStack(t, st)
	c := company.String()

	p := b.get("/receivables/aging").page(t)
	holds(t, "the aging", p.mainText(), "Receivables aging", "Company 2000 Acme GmbH Key date 2026-12-10 Company currency EUR",
		"Open amount by bucket in EUR", "Not yet due 1 to 30 days Over 30 days disputed Open amount",
		"BP100042 Northwind Traders 2 100.00 EUR (20.00) EUR 0.00 EUR 0.00 EUR 80.00 EUR", "Total 1 customers 2 100.00 EUR (20.00) EUR")
	got := st.asked("key_date")
	for param, want := range map[string]string{"legal_entity_id": c, "key_date": "2026-12-10", "page_size": "25", "group_by": "", "open_on": "", "format": ""} {
		if got.Get(param) != want {
			t.Errorf("the aging's call, %s: got %q, want %q", param, got.Get(param), want)
		}
	}
	links := map[string]bool{}
	for _, a := range p.all("a", "") {
		links[attrOf(a, "href")] = true
	}
	for _, want := range []string{"/receivables/statement?customer=" + customer.String() + "&legal_entity_id=" + c + "&to=2026-12-10",
		"/receivables/aging.csv?key_date=2026-12-10&legal_entity_id=" + c} {
		if !links[sorted(want)] {
			t.Errorf("the aging: no link to %s among %v", sorted(want), links)
		}
	}
	if next := nextPageOf(p, 0); !strings.Contains(next, "page=t2") {
		t.Errorf("next page: got %q, want the API's token", next)
	}

	g := b.get("/receivables/aging?legal_entity_id=" + c + "&key_date=2026-11-30&aging_days=10,20&open_on=key_date&aging_basis=document_date" +
		"&group_by=profit_center&page=t2").page(t)
	holds(t, "the aging by profit center", g.mainText(), "Profit center Name Customers Items",
		"Without a profit center – 1 1 0.00 EUR (20.00) EUR", "PC-NORTH North 1 1 100.00 EUR", "Total – 1 2")
	got = st.asked("group_by")
	for param, want := range map[string]string{"key_date": "2026-11-30", "aging_days": "10,20", "open_on": "key_date", "aging_basis": "document_date",
		"group_by": "profit_center", "page_token": "t2"} {
		if got.Get(param) != want {
			t.Errorf("the grouped aging's call, %s: got %q, want %q", param, got.Get(param), want)
		}
	}
}

// TestReceivablesAgingCSV: the download is the API's CSV of every page,
// its header once and its cells as the API wrote them; a filter that is
// none is said without asking the API, its refusal on a page of its own,
// more pages than the limit too.
func TestReceivablesAgingCSV(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := receivablesStub(company, uuid.New())
	_, b, _ := stubStack(t, st)
	path := "/receivables/aging.csv?legal_entity_id=" + company.String() + "&key_date=2026-12-10&group_by=customer"
	r := b.get(path)
	status(t, "the download", r, http.StatusOK)
	want := "\ufeffrow,id,code,name,currency,customer_count,item_count,amount,not_due\ncustomer,1,BP1,\"North, wind\",EUR,1,1,10.00,10.00\n" +
		"customer,2,BP2,'=Contoso,EUR,1,1,5.00,5.00\ntotal,,,,EUR,2,2,15.00,15.00\n"
	if r.body != want {
		t.Errorf("the download: got %q, want %q", r.body, want)
	}
	if got := r.header.Get("Content-Disposition"); got != `attachment; filename="receivables-aging-2026-12-10.csv"` {
		t.Errorf("Content-Disposition: got %q", got)
	}
	if got := st.asked("format"); got.Get("page_size") != "500" || got.Get("page_token") != "c2" || got.Get("group_by") != "customer" {
		t.Errorf("the download's last call: got %v, want pages of 500 with the filters", got)
	}

	for name, tc := range map[string]struct {
		path   string
		route  http.HandlerFunc
		status int
		want   string
	}{
		"no company":   {"/receivables/aging.csv?key_date=2026-12-10", nil, 400, "A filter in the address is not valid."},
		"no key date":  {"/receivables/aging.csv?legal_entity_id=" + company.String(), nil, 400, "A filter in the address is not valid."},
		"no days":      {path + "&aging_days=9,3", nil, 400, "A filter in the address is not valid."},
		"no grouping":  {"/receivables/aging.csv?legal_entity_id=" + company.String() + "&key_date=2026-12-10&group_by=region", nil, 400, "not valid"},
		"refused":      {path, answer(403, problemJSON(403, "identity.permission_missing")), 403, "You do not have the permission this needs."},
		"API down":     {path, answer(500, problemJSON(500, "platform.internal")), 503, ""},
		"too many":     {path, func(w http.ResponseWriter, _ *http.Request) { agingCSV(w, "") }, 422, "more than 10,000 rows"},
		"out of range": {path, answer(422, problemJSON(422, "receivables.key_date_out_of_range")), 422, "Choose a key date in the years 1900 to 2999."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := receivablesStub(company, uuid.New())
			var calls atomic.Int32
			h := st.routes["GET /v1/receivables-aging"]
			if tc.route != nil {
				h = tc.route
			}
			st.routes["GET /v1/receivables-aging"] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != (tc.route != nil) {
				t.Errorf("the API asked: got %v, want %v", got, tc.route != nil)
			}
		})
	}
}

// TestReceivablesAgingRefused: a filter the workspace cannot read is said
// without asking the API; the API's refusal by its code, the filters kept;
// a person who sees no company is told so.
func TestReceivablesAgingRefused(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	c := company.String()
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
		called bool
	}{
		"no company id": {"", nil, "/receivables/aging?legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"no choice":     {"", nil, "/receivables/aging?open_on=yesterday", 400, "A filter in the address is not valid.", false},
		"no date":       {"", nil, "/receivables/aging?key_date=10.12.2026", 422, "Enter a date as year-month-day", false},
		"no days":       {"", nil, "/receivables/aging?aging_days=a", 422, "Enter up to six numbers of days", false},
		"no today":      {"GET /v1/legal-entities/", answer(500, problemJSON(500, "platform.internal")), "/receivables/aging", 422, "Enter a date as", false},
		"no company":    {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/receivables/aging", 200, "No company to show", false},
		"out of range": {"GET /v1/receivables-aging", answer(422, problemJSON(422, "receivables.key_date_out_of_range")),
			"/receivables/aging?legal_entity_id=" + c + "&key_date=3000-01-01", 422, "The aging could not be shown Choose a key date in the years 1900 to 2999.", true},
		"refused": {"GET /v1/receivables-aging", answer(403, problemJSON(403, "identity.permission_missing")), "/receivables/aging", 403,
			"You do not have the permission this needs.", true},
		"API down": {"GET /v1/receivables-aging", answer(500, problemJSON(500, "platform.internal")), "/receivables/aging", 503, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := receivablesStub(company, uuid.New())
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			h := st.routes["GET /v1/receivables-aging"]
			st.routes["GET /v1/receivables-aging"] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != tc.called {
				t.Errorf("the API asked: got %v, want %v", got, tc.called)
			}
		})
	}
}

// TestCustomerStatementStubbed: a link names the customer by its id, which
// is not looked up; the statement shows each currency's balances beside
// the company's figures, the lines where they stand on the last day, each
// linked to its entry, the customer to its page; the next page keeps the
// customer and the period. A number typed is looked up as a customer's,
// and a person who may not look customers up is told so, while a link
// still opens the statement, with no link to the customer.
func TestCustomerStatementStubbed(t *testing.T) {
	t.Parallel()
	company, customer := uuid.New(), uuid.New()
	st := receivablesStub(company, customer)
	var lookups atomic.Int32
	partners := st.routes["GET /v1/business-partners"]
	st.routes["GET /v1/business-partners"] = func(w http.ResponseWriter, r *http.Request) { lookups.Add(1); partners(w, r) }
	_, b, _ := stubStack(t, st)
	c := company.String()

	p := b.get("/receivables/statement?customer=" + customer.String()).page(t)
	holds(t, "the statement", p.mainText(), "Customer account statement", "Customer Northwind Traders BP100042 Company 2000 Acme GmbH",
		"Period 2026-01-01 to 2026-12-10", "Balance in EUR 2 lines", "Brought forward 40.00 EUR 40.00 EUR", "Open at the period's end 100.00 EUR 100.00 EUR",
		"Balance in USD 1 lines", "Credits (10.00) USD (9.00) EUR",
		"2026-03-12 100000 DR INV-77 100.00 EUR 100.00 EUR Open due 2026-04-11", "2026-03-20 100001 DZ – (40.00) EUR (40.00) EUR Cleared 2026-03-20 100001",
		"2026-04-02 100009 DZ – (10.00) USD (9.00) EUR Clearing across currencies")
	got := st.asked("customer_id")
	for param, want := range map[string]string{"legal_entity_id": c, "customer_id": customer.String(), "from": "2026-01-01", "to": "2026-12-10", "page_size": "25"} {
		if got.Get(param) != want {
			t.Errorf("the statement's call, %s: got %q, want %q", param, got.Get(param), want)
		}
	}
	if lookups.Load() != 0 {
		t.Errorf("a customer named by its id: got %d lookups, want none", lookups.Load())
	}
	if got := inputValue(p, "customer"); got != "BP100042" {
		t.Errorf("the customer's box: got %q, want the customer's number", got)
	}
	links := map[string]bool{}
	for _, a := range p.all("a", "") {
		links[attrOf(a, "href")] = true
	}
	if !links["/customers/"+customer.String()] {
		t.Errorf("the statement: no link to the customer's page among %v", links)
	}
	entries := 0
	for l := range links {
		if strings.HasPrefix(l, "/journal/entries/") {
			entries++
		}
	}
	if entries != 4 {
		t.Errorf("links to entries: got %d, want the three lines' and the clearing's", entries)
	}
	next := nextPageOf(p, 0)
	want := url.Values{"customer": {customer.String()}, "legal_entity_id": {c}, "from": {"2026-01-01"}, "to": {"2026-12-10"}, "page": {"s2"}}
	if next != "/receivables/statement?"+want.Encode() {
		t.Errorf("next page: got %q, want the customer, the period and the API's token", next)
	}

	b.get(next).page(t)
	if got := st.asked("customer_id").Get("page_token"); got != "s2" {
		t.Errorf("the next page's call: got the token %q, want s2", got)
	}

	b.get("/receivables/statement?customer=BP100042&from=2026-06-01&to=2026-06-30").page(t)
	if got := st.asked("role"); got.Get("number") != "BP100042" || got.Get("role") != "customer" {
		t.Errorf("the lookup: got %v, want the number among customers", got)
	}
	if got := st.asked("customer_id"); got.Get("customer_id") != customer.String() || got.Get("from") != "2026-06-01" || got.Get("to") != "2026-06-30" {
		t.Errorf("the statement's call: got %v, want the customer looked up over June", got)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables, permReadCompanies))
	_, b, _ = stubStack(t, st)
	r := b.get("/receivables/statement?customer=BP100042")
	status(t, "a number typed without the lookup", r, http.StatusUnprocessableEntity)
	holds(t, "a number typed without the lookup", r.page(t).mainText(), "You may not look this up")
	p = b.get("/receivables/statement?customer=" + customer.String()).page(t)
	if got := inputValue(p, "customer"); got != customer.String() {
		t.Errorf("the customer's box without the lookup: got %q, want the id", got)
	}
	for _, a := range p.all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, "/customers/") || strings.HasPrefix(href, "/journal/entries/") {
			t.Errorf("a person who reads neither customers nor entries: got a link to %s", href)
		}
	}
}

// TestCustomerStatementRefused: what the workspace cannot read is said
// without asking for the statement; the lookup's refusals and failure in
// the customer's field; the API's refusal by its code.
func TestCustomerStatementRefused(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	c := company.String()
	id := "&customer=" + uuid.NewString()
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
		called bool
	}{
		"no company id":  {"", nil, "/receivables/statement?legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"no company":     {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/receivables/statement", 200, "No company to show", false},
		"no customer":    {"", nil, "/receivables/statement", 200, "Choose a customer", false},
		"no from":        {"", nil, "/receivables/statement?from=x" + id, 422, "Enter a date as year-month-day", false},
		"no today":       {"GET /v1/legal-entities/", answer(500, problemJSON(500, "platform.internal")), "/receivables/statement?x=1" + id, 422, "Enter a date", false},
		"unknown":        {"GET /v1/business-partners", answer(200, `{"items":[]}`), "/receivables/statement?customer=BP9", 422, "No customer has this number or a name that begins so.", false},
		"lookup refused": {"GET /v1/business-partners", answer(403, problemJSON(403, "identity.permission_missing")), "/receivables/statement?customer=BP9", 422, "You may not look this up", false},
		"lookup failed":  {"GET /v1/business-partners", answer(500, problemJSON(500, "platform.internal")), "/receivables/statement?customer=BP9", 422, "could not be looked up just now", false},
		"period refused": {"GET /v1/customer-account-statement", answer(422, problemJSON(422, "request.validation_failed")), "/receivables/statement?legal_entity_id=" + c + id, 422, "The statement could not be shown A filter is not valid", true},
		"API down":       {"GET /v1/customer-account-statement", answer(500, problemJSON(500, "platform.internal")), "/receivables/statement?x=1" + id, 503, "", true},
		"too large":      {"GET /v1/customer-account-statement", answer(422, problemJSON(422, "receivables.amount_too_large")), "/receivables/statement?x=1" + id, 422, "An amount is too large", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := receivablesStub(company, uuid.New())
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			h := st.routes["GET /v1/customer-account-statement"]
			st.routes["GET /v1/customer-account-statement"] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != tc.called {
				t.Errorf("the statement asked: got %v, want %v", got, tc.called)
			}
		})
	}
}

// TestReceivablesWithoutMe: when the person cannot be read, each of the
// lane's pages says the workspace is unavailable and asks nothing more.
func TestReceivablesWithoutMe(t *testing.T) {
	t.Parallel()
	st := receivablesStub(uuid.New(), uuid.New())
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/receivables/aging", "/receivables/aging.csv", "/receivables/statement"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
}
