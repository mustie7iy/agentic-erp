package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// customerPerms are every permission the customers' screens hide by, with
// those of the companies' names and the approvals.
var customerPerms = []string{permReadSuppliers, permCreateSuppliers, permReadCredit, permWriteCredit, permReadSalesData, permReadSalesOrders,
	permReadReceivables, permReadCompanies, permReadApprovals, permReadAccounts}

// stubDay is the stubs' day.
var stubDay = time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)

// customerJSON is a business partner with the customer role in the
// companies given (none: no company data).
func customerJSON(id uuid.UUID, companies ...uuid.UUID) string {
	cs := []string{}
	for _, c := range companies {
		cs = append(cs, fmt.Sprintf(`{"legal_entity_id":%q,"reconciliation_account_id":%q,"reconciliation_account_number":"120000","payment_term_code":"NT30",
			"is_posting_blocked":false}`, c, uuid.New()))
	}
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"number":"C0001","kind":"organization","name":"Northwind","country_code":"AE","status":"active","roles":["customer"],"supplier_companies":[],
		"customer_companies":[%s],"addresses":[],"tax_identifiers":[],"extensions":{}}`, id, uuid.NewString(), strings.Join(cs, ","))
}

// stubLimit is a customer's credit limit in the company, active, its
// change waiting when pending names one.
func stubLimit(customer, company uuid.UUID, pending gen.OptUUID) gen.CustomerCreditLimit {
	return gen.CustomerCreditLimit{ID: uuid.New(), Version: 3, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay, LegalEntityID: company,
		CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: customer, CustomerNumber: "C0001", CustomerName: "Northwind", Limit: eur("5000.00"),
		ValidTo: gen.NewOptDate(stubDay), Status: "active", PendingChangeID: pending}
}

// stubExposure is a customer's exposure in the company: over its limit
// when limited, else with no limit.
func stubExposure(customer, company uuid.UUID, limited bool) gen.CreditExposure {
	e := gen.CreditExposure{LegalEntityID: company, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: customer, CustomerNumber: "C0001",
		CustomerName: "Northwind", Currency: "EUR", Day: stubDay, OpenItemCount: 2, OpenItems: eur("4000.00"), OpenOrderCount: 1, OpenOrders: eur("1050.00"),
		Exposure: eur("5050.00"), IsWithinLimit: true}
	if limited {
		e.HasLimit, e.IsWithinLimit, e.Limit, e.Available = true, false, gen.NewOptMoney(eur("5000.00")), gen.NewOptMoney(eur("-50.00"))
	}
	return e
}

// TestCustomersStubbed: the list asks for the customer role with a next
// page and refuses a number too long before the API; a customer's page
// shows its companies, its exposure in the first or the chosen one, its
// limits and sales data with a page more of each, and the ways to its
// documents; a reader without the credit's and the sales data's
// permissions reads neither; each refusal is said in its place.
func TestCustomersStubbed(t *testing.T) {
	t.Parallel()
	id, first, second := uuid.New(), uuid.New(), uuid.New()
	limits := gen.CustomerCreditLimitPage{Items: []gen.CustomerCreditLimit{stubLimit(id, first, gen.NewOptUUID(uuid.New()))},
		NextPageToken: gen.NewOptString("l2")}
	sales := gen.CustomerSalesDataPage{Items: []gen.CustomerSalesData{{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay,
		LegalEntityID: first, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: id, CustomerNumber: "C0001", CustomerName: "Northwind",
		PriceGroup: gen.NewOptString("RETAIL"), PriceGroupName: gen.NewOptString("Retail")}}, NextPageToken: gen.NewOptString("s2")}
	exposure := stubExposure(id, first, true)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                               answer(200, meJSON(customerPerms...)),
		"GET /v1/legal-entities":                   answer(200, stubCompanyJSON(first)),
		"GET /v1/business-partners":                answer(200, `{"items":[`+customerJSON(id)+`],"next_page_token":"p2"}`),
		"GET /v1/business-partners/" + id.String(): answer(200, customerJSON(id, first, second)),
		"GET /v1/credit-limits":                    answerOf(t, &limits),
		"GET /v1/customer-sales-data":              answerOf(t, &sales),
		"GET /v1/credit-exposure":                  answerOf(t, &exposure),
	}}
	_, b, _ := stubStack(t, st)
	l := b.get("/customers?name_prefix=No&page=p1").page(t)
	holds(t, "the list", l.mainText(), "Customers", "C0001 Northwind AE Organization Active", "New customer")
	if more := nextPageOf(l, 0); more != "/customers?name_prefix=No&page=p2" {
		t.Errorf("next page: got %q", more)
	}
	if sent := st.queries[len(st.queries)-1]; sent.Get("role") != "customer" || sent.Get("page_token") != "p1" {
		t.Errorf("the list's query: got %v, want the customer role at page p1", sent)
	}
	r := b.get("/customers?number=" + strings.Repeat("9", 21))
	status(t, "a number too long", r, http.StatusBadRequest)
	holds(t, "a number too long", r.page(t).mainText(), "A customer number has at most 20 characters.")

	p := b.get(customerPath(id) + "?done=created").page(t)
	holds(t, "the customer", p.mainText(), "Customer C0001 Active", "Name Northwind", "The customer was requested.", "Its sales orders", "Its invoices",
		"Its account statement", "Acme FZE 120000 NT30 No Shown", second.String()+" 120000 NT30 No Show", "Open items (2)", "Over the limit",
		"2000 Acme GmbH", "Active A change waits for approval", "RETAIL Retail", "This customer has no address.")
	if got := exposureAsked(st); got.Get("legal_entity_id") != first.String() || got.Get("customer_id") != id.String() {
		t.Errorf("the exposure asked: got %v, want the first company's", got)
	}
	links := map[string]bool{}
	walk(p.doc, func(n *html.Node) {
		if n.Data == "a" {
			links[attrOf(n, "href")] = true
		}
	})
	for _, want := range []string{"/sales-orders?customer_id=" + id.String(), "/customer-invoices?customer_id=" + id.String(),
		ui.ReceivablesStatementFor(id.String(), first.String()), ui.CustomerCreditLimitPath(id.String()), ui.CustomerIn(id.String(), second.String()),
		ui.CustomerCreditLimitIn(id.String(), first.String()), customerPath(id) + "?limits_page=l2", customerPath(id) + "?sales_page=s2"} {
		if !links[want] {
			t.Errorf("link %q: not on the customer's page", want)
		}
	}
	b.get(ui.CustomerIn(id.String(), second.String()))
	if got := exposureAsked(st); got.Get("legal_entity_id") != second.String() {
		t.Errorf("the exposure asked: got %v, want the second company's", got)
	}
	b.get(customerPath(id) + "?limits_page=l2&sales_page=s2")
	tokens := map[string]bool{}
	for _, q := range st.queries {
		tokens[q.Get("page_token")] = true
	}
	if !tokens["l2"] || !tokens["s2"] {
		t.Errorf("the next pages asked: got %v, want l2 and s2", tokens)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadSuppliers))
	asked := len(st.queries)
	reader := b.get(customerPath(id)).page(t).mainText()
	for _, absent := range []string{"Open items", "Credit limits", "Sales data", "Its sales orders", "Its account statement", "Set the credit limit"} {
		if strings.Contains(reader, absent) {
			t.Errorf("a reader: the page holds %q", absent)
		}
	}
	if got := len(st.queries) - asked; got != 2 { // who the person is, the customer
		t.Errorf("a reader: %d calls, want 2", got)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(customerPerms...))
	st.routes["GET /v1/credit-limits"] = answer(403, problemJSON(403, "auth.forbidden"))
	st.routes["GET /v1/customer-sales-data"] = answer(400, problemJSON(400, "request.invalid_page_token"))
	st.routes["GET /v1/credit-exposure"] = answer(422, problemJSON(422, "sales.unknown_tax_code"))
	refused := b.get(customerPath(id)).page(t)
	holds(t, "the reads refused", refused.mainText(), "no longer an output tax code")
	for _, id := range []string{"limits-refusal-title", "sales-refusal-title", "exposure-refusal-title"} {
		if byID(refused, id) == nil {
			t.Errorf("the reads refused: no %s", id)
		}
	}
	for path, down := range map[string]string{"limits": "GET /v1/credit-limits", "sales": "GET /v1/customer-sales-data", "exposure": "GET /v1/credit-exposure"} {
		st.routes[down] = answer(500, problemJSON(500, "platform.internal"))
		status(t, path+" down", b.get(customerPath(id)), http.StatusServiceUnavailable)
		st.routes[down] = answer(400, problemJSON(400, "request.invalid_page_token"))
	}
	none := uuid.New()
	st.routes["GET /v1/business-partners/"+none.String()] = answer(200, customerJSON(none))
	holds(t, "a customer in no company", b.get(customerPath(none)).page(t).mainText(), "it is set up in no company")
	st.routes["GET /v1/business-partners/"+none.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "an unknown customer", b.get(customerPath(none)), http.StatusNotFound)
	st.routes["GET /v1/business-partners/"+none.String()] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "a customer refused", b.get(customerPath(none)), http.StatusForbidden)
	status(t, "a customer by no id", b.get("/customers/x"), http.StatusNotFound)
	st.routes["GET /v1/business-partners"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get("/customers"), http.StatusForbidden)
}

// exposureAsked is the query of the latest exposure the page asked for:
// the only read that names a company and no page size.
func exposureAsked(st *stubbed) url.Values {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := len(st.queries) - 1; i >= 0; i-- {
		if q := st.queries[i]; q.Has("legal_entity_id") && !q.Has("page_size") {
			return q
		}
	}
	return nil
}

// customerValues are the new customer's form with everything filled.
func customerValues(token string, company uuid.UUID) url.Values {
	v := supplierValues(token, company)
	for _, bank := range []string{ui.FieldSupplierBankScheme, ui.FieldSupplierBankNumber, ui.FieldSupplierBankBIC, ui.FieldSupplierBankInst,
		ui.FieldSupplierBankTransit, ui.FieldSupplierBankCountry, ui.FieldSupplierBankHolder, ui.FieldSupplierBankFrom} {
		v.Del(bank)
	}
	v.Set(ui.FieldSupplierAccount, "120000")
	return v
}

// TestNewCustomerStubbed: the form sends a customer with its company data
// as customer_companies, its reconciliation account looked up by number,
// and goes to the new customer's page; a form not valid is not sent; a
// refusal marks the fields it names in the customers' words; a person who
// may not request partners is refused the form, GET and POST, with
// nothing sent.
func TestNewCustomerStubbed(t *testing.T) {
	t.Parallel()
	created, company, account := uuid.New(), uuid.New(), uuid.New()
	var mu sync.Mutex
	var bodies []string
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(customerPerms...)),
		"GET /v1/legal-entities": answer(200, stubCompanyJSON(company)),
		"GET /v1/accounts": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,
			"updated_at":"2026-10-22T10:00:00Z","chart_id":%q,"number":"120000","name":"Receivables","account_type":"asset","is_balance_sheet":true,
			"reconciliation_kind":"customer","status":"active","company_settings":[]}]}`, account, uuid.New(), uuid.New())),
		"POST /v1/business-partners": func(w http.ResponseWriter, r *http.Request) {
			sent, _ := io.ReadAll(r.Body) // a test's own stub
			mu.Lock()
			bodies = append(bodies, string(sent))
			mu.Unlock()
			answer(201, customerJSON(created))(w, r)
		},
	}}
	_, b, token := stubStack(t, st)
	holds(t, "the empty form", b.get("/customers/new").page(t).mainText(), "New customer", "The customer", "Company data", "Receivables account",
		"Legal address", "Tax identifier", "Request the customer")
	r := b.do(http.MethodPost, "/customers/new", customerValues(token, company))
	if r.status != http.StatusSeeOther || r.location() != customerPath(created)+"?done=created" {
		t.Fatalf("the form: got %d to %q, want the new customer's page: %s", r.status, r.location(), r.body)
	}
	want := fmt.Sprintf(`{"kind":"organization","name":"Tyrell","legal_name":"Tyrell Corp. FZE","country_code":"AE","language":"en","roles":["customer"],`+
		`"customer_companies":[{"legal_entity_id":%q,"reconciliation_account_id":%q,"payment_term_code":"NT30"}],`+
		`"addresses":[{"purpose":"legal","line1":"1 Main St","line2":"Floor 2","city":"Dubai","postal_code":"00000","region":"Dubai","country_code":"AE","valid_from":"2026-01-01"}],`+
		`"tax_identifiers":[{"scheme":"AE_VAT_TRN","value":"100234567890003"}],"reason":"Onboarding"}`, company, account)
	if len(bodies) != 1 || bodies[0] != want {
		t.Errorf("the request: got %v, want %s", bodies, want)
	}
	bad := customerValues(token, company)
	bad.Set(ui.FieldSupplierCountry, "")
	r = b.do(http.MethodPost, "/customers/new", bad)
	status(t, "a form not valid", r, http.StatusUnprocessableEntity)
	holds(t, "a form not valid", r.page(t).mainText(), "Check these fields")
	refused := &gen.Problem{Type: "about:blank", Title: "Stubbed", Status: 422, Code: "partner.invalid_reconciliation_account",
		Errors: []gen.FieldError{{Field: "customer_companies[0].reconciliation_account_id", Code: "invalid", Message: "not receivables"}}}
	body, _ := refused.MarshalJSON() // a generated schema's own encoder
	st.routes["POST /v1/business-partners"] = answer(422, string(body))
	r = b.do(http.MethodPost, "/customers/new", customerValues(token, company))
	status(t, "a refused account", r, http.StatusUnprocessableEntity)
	holds(t, "a refused account", r.page(t).mainText(), "not a receivables reconciliation account", "The service refused this value.")
	if strings.Contains(r.body, "100234567890003") {
		t.Error("a refused form: holds the tax identifier")
	}
	if len(bodies) != 1 {
		t.Errorf("a form not valid: sent %d requests, want the first alone", len(bodies))
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadSuppliers))
	g := b.get("/customers/new")
	status(t, "the form barred", g, http.StatusForbidden)
	holds(t, "the form barred", g.page(t).mainText(), "You may not request customers.")
	if offeredForm(g.page(t), ui.NewCustomerPath) != nil {
		t.Error("the form barred: a form is offered")
	}
	status(t, "a request barred", b.do(http.MethodPost, "/customers/new", customerValues(token, company)), http.StatusForbidden)
	status(t, "a form with no key", b.do(http.MethodPost, "/customers/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
}

// limitStub answers the credit limit's page: the exposure, the limit
// (none when nil) and its changes, recording what the writes send.
type limitStub struct {
	mu    sync.Mutex
	sent  []string
	limit *gen.CustomerCreditLimit
}

// record answers a write with the status and the limit, after noting
// its path, If-Match, key and body.
func (ls *limitStub) record(t *testing.T, status int, l gen.CustomerCreditLimit) http.HandlerFunc {
	t.Helper()
	body, err := l.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body) // a test's own stub
		ls.mu.Lock()
		ls.sent = append(ls.sent, r.Method+" "+r.URL.Path+" "+r.Header.Get("If-Match")+" "+r.Header.Get("Idempotency-Key")+" "+string(sent))
		ls.mu.Unlock()
		w.Header().Set("ETag", `"4"`)
		answer(status, string(body))(w, r)
	}
}

// limits answers the limit read, or none.
func (ls *limitStub) limits(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		page := gen.CustomerCreditLimitPage{Items: []gen.CustomerCreditLimit{}}
		if ls.limit != nil {
			page.Items = append(page.Items, *ls.limit)
		}
		answerOf(t, &page)(w, r)
	}
}

// TestCustomerLimitStubbed: with no company the page asks for one, or
// takes the only one; a first limit is set with the amount in the
// currency's digits and the days typed, and the page says it waits for
// approval; a limit is changed with the version read, a day emptied sent
// as null, and a change that holds says so; a change waiting shows its
// approval request and no form; what is not valid is not sent, a refusal
// is said with what was typed kept; a person who may not set limits is
// refused, GET and POST, with nothing read or sent.
func TestCustomerLimitStubbed(t *testing.T) {
	t.Parallel()
	id, company, other, request, change := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exposure := stubExposure(id, company, false)
	ls := &limitStub{}
	changes := gen.CreditLimitChangePage{Items: []gen.CreditLimitChange{{ID: change, Version: 1, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay,
		LegalEntityID: company, CustomerID: id, Kind: "change", Status: "pending", Limit: eur("6000.00"), LimitBefore: gen.NewOptMoney(eur("5000.00")),
		WorkflowRequestID: gen.NewOptUUID(request), RequestedBy: uuid.New()}, {ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay,
		Kind: "create", Status: "applied", Limit: eur("5000.00"), RequestedBy: uuid.New(), DecidedAt: gen.NewOptDateTime(stubDay)}},
		NextPageToken: gen.NewOptString("c2")}
	first := stubLimit(id, company, gen.OptUUID{})
	first.Status = "pending"
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                   answer(200, meJSON(customerPerms...)),
		"GET /v1/legal-entities":       answer(200, stubCompanyJSON(company)),
		"GET /v1/principal-names":      answer(200, `{"items":[]}`),
		"GET /v1/credit-exposure":      answerOf(t, &exposure),
		"GET /v1/credit-limits":        ls.limits(t),
		"GET /v1/credit-limit-changes": answerOf(t, &changes),
		"POST /v1/credit-limits":       ls.record(t, 201, first),
		"PATCH /v1/credit-limits/":     ls.record(t, 200, stubLimit(id, company, gen.OptUUID{})),
	}}
	_, b, token := stubStack(t, st)
	path := ui.CustomerCreditLimitPath(id.String())
	in := ui.CustomerCreditLimitIn(id.String(), company.String())

	only := b.get(path).page(t)
	holds(t, "the only company", only.mainText(), "Credit limit", "Customer Northwind", "Company 2000 Acme GmbH", "No credit limit is set in this company yet.",
		"Set the limit", "No limit in effect")
	form := offeredForm(only, path)
	if form == nil || field(form, ui.FieldCompany) != company.String() || field(form, ui.FieldIfMatch) != "" {
		t.Fatal("a first limit: no form for the company, or one with a version")
	}
	two := strings.Replace(stubCompanyJSON(company), `]}`, ","+strings.TrimSuffix(strings.TrimPrefix(stubCompanyJSON(other), `{"items":[`), `]}`)+`]}`, 1)
	st.routes["GET /v1/legal-entities"] = answer(200, two)
	choose := b.get(path).page(t)
	holds(t, "two companies", choose.mainText(), "A customer has one credit limit in each company.", "Show the limit")
	if offeredForm(choose, path) == nil {
		t.Error("two companies: the choice is not offered")
	}

	send := func(values map[string]string, ifMatch string) response {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {"0b6c5c2e-3a55-4f39-9a5a-1f6f0f6c9a01"}, ui.FieldCompany: {company.String()},
			ui.FieldIfMatch: {ifMatch}}
		for k, x := range values {
			v.Set(k, x)
		}
		return b.do(http.MethodPost, path, v)
	}
	r := send(map[string]string{ui.FieldLimitAmount: "5000", ui.FieldLimitTo: "2027-12-31"}, "")
	if r.status != http.StatusSeeOther || r.location() != in+"&done=requested" {
		t.Fatalf("a first limit: got %d to %q: %s", r.status, r.location(), r.body)
	}
	want := fmt.Sprintf(`POST /v1/credit-limits  0b6c5c2e-3a55-4f39-9a5a-1f6f0f6c9a01 {"legal_entity_id":%q,"customer_id":%q,"limit":{"amount":"5000.00","currency":"EUR"},"valid_to":"2027-12-31"}`,
		company, id)
	if len(ls.sent) != 1 || ls.sent[0] != want {
		t.Errorf("a first limit: sent %v, want %s", ls.sent, want)
	}
	holds(t, "the limit requested", b.get(r.location()).page(t).mainText(), "The limit was asked for.")

	for name, values := range map[string]map[string]string{
		"no amount":       {ui.FieldLimitAmount: ""},
		"a signed amount": {ui.FieldLimitAmount: "-5"},
		"a wrong day":     {ui.FieldLimitAmount: "5", ui.FieldLimitFrom: "tomorrow"},
	} {
		r := send(values, "")
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), "Check these fields")
	}
	if len(ls.sent) != 1 {
		t.Errorf("forms not valid: sent %v", ls.sent)
	}

	limit := stubLimit(id, company, gen.OptUUID{})
	ls.limit = &limit
	page := b.get(in).page(t)
	holds(t, "a limit", page.mainText(), "The limit now", "Change the limit", "First limit Applied", "Change Waiting for approval")
	if f := offeredForm(page, path); f == nil || field(f, ui.FieldIfMatch) != `"3"` || field(f, ui.FieldLimitTo) != "2026-10-22" {
		t.Error("a limit: its form does not hold its version and its days")
	}
	r = send(map[string]string{ui.FieldLimitAmount: "4000.5"}, `"3"`)
	if r.status != http.StatusSeeOther || r.location() != in+"&done=changed" {
		t.Fatalf("a change: got %d to %q: %s", r.status, r.location(), r.body)
	}
	want = fmt.Sprintf(`PATCH /v1/credit-limits/%s "3" 0b6c5c2e-3a55-4f39-9a5a-1f6f0f6c9a01 {"limit":{"amount":"4000.50","currency":"EUR"},"valid_to":null}`, limit.ID)
	if len(ls.sent) != 2 || ls.sent[1] != want {
		t.Errorf("a change: sent %v, want %s", ls.sent, want)
	}
	st.routes["PATCH /v1/credit-limits/"] = ls.record(t, 200, stubLimit(id, company, gen.NewOptUUID(change)))
	if r = send(map[string]string{ui.FieldLimitAmount: "6000"}, `"3"`); r.location() != in+"&done=requested" {
		t.Errorf("a raise: got %d to %q, want it requested", r.status, r.location())
	}
	st.routes["PATCH /v1/credit-limits/"] = answer(409, problemJSON(409, "credit.change_pending"))
	r = send(map[string]string{ui.FieldLimitAmount: "7000"}, `"3"`)
	status(t, "a change refused", r, http.StatusConflict)
	holds(t, "a change refused", r.page(t).mainText(), "The limit was not set", "already waits for approval")
	if f := offeredForm(r.page(t), path); f == nil || field(f, ui.FieldLimitAmount) != "7000" {
		t.Error("a change refused: the amount typed is not kept")
	}
	st.routes["PATCH /v1/credit-limits/"] = answer(412, problemJSON(412, "request.precondition_failed"))
	r = send(map[string]string{ui.FieldLimitAmount: "7000"}, `"2"`)
	if f := offeredForm(r.page(t), path); f == nil || field(f, ui.FieldIfMatch) != `"2"` {
		t.Error(`a change made meanwhile: got a form at another version, want it kept at "2", the version it was opened at`)
	}

	waiting := stubLimit(id, company, gen.NewOptUUID(change))
	ls.limit = &waiting
	w := b.get(in).page(t)
	holds(t, "a change waiting", w.mainText(), "The limit takes the change once another person approves it")
	if offeredForm(w, path) != nil {
		t.Error("a change waiting: a form is offered")
	}
	links := map[string]bool{}
	walk(w.doc, func(n *html.Node) {
		if n.Data == "a" {
			links[attrOf(n, "href")] = true
		}
	})
	if !links[ui.ApprovalsPath+"/"+request.String()] || !links[path+"?changes_page=c2&legal_entity_id="+company.String()] {
		t.Errorf("a change waiting: links %v, want its approval request and the next page of changes", links)
	}

	st.routes["GET /v1/credit-limit-changes"] = answer(403, problemJSON(403, "auth.forbidden"))
	if byID(b.get(in).page(t), "changes-refusal-title") == nil {
		t.Error("the changes refused: not said in their place")
	}
	st.routes["GET /v1/credit-limit-changes"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the changes down", b.get(in), http.StatusServiceUnavailable)
	st.routes["GET /v1/credit-exposure"] = answer(422, problemJSON(422, "ledger.no_exchange_rate"))
	ls.limit = nil
	holds(t, "the exposure refused", b.get(in).page(t).mainText(), "no exchange rate")
	st.routes["GET /v1/credit-exposure"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "an unknown customer", b.get(in), http.StatusNotFound)
	st.routes["GET /v1/credit-exposure"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the exposure down", b.get(in), http.StatusServiceUnavailable)
	st.routes["GET /v1/credit-exposure"] = answerOf(t, &exposure)
	st.routes["GET /v1/credit-limits"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the limits refused", b.get(in), http.StatusForbidden)
	st.routes["GET /v1/credit-limits"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the limits down", b.get(in), http.StatusServiceUnavailable)
	status(t, "a write on the limits down", send(map[string]string{ui.FieldLimitAmount: "1"}, ""), http.StatusServiceUnavailable)
	st.routes["GET /v1/credit-limits"] = ls.limits(t)
	st.routes["POST /v1/credit-limits"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "a write down", send(map[string]string{ui.FieldLimitAmount: "1"}, ""), http.StatusServiceUnavailable)

	status(t, "a page by no id", b.get(ui.CustomersPath+"/x/"+ui.CustomerCreditLimit), http.StatusNotFound)
	status(t, "a write by no id", b.do(http.MethodPost, ui.CustomersPath+"/x/"+ui.CustomerCreditLimit, url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "a form with no key", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	r = b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, ui.FieldCompany: {"x"}})
	status(t, "a form with no company", r, http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadSuppliers, permReadCredit))
	sent := len(ls.sent)
	g := b.get(in)
	status(t, "the page barred", g, http.StatusForbidden)
	holds(t, "the page barred", g.page(t).mainText(), "You may not set credit limits.")
	status(t, "a write barred", send(map[string]string{ui.FieldLimitAmount: "1"}, ""), http.StatusForbidden)
	if len(ls.sent) != sent {
		t.Error("a write barred: sent")
	}
}

// TestCustomerEdgesStubbed: with the API down at the person's own read,
// no customer page is drawn or sent; with no company the person sees,
// or when they cannot be read, the limit's page offers none to choose; the changes are read from the
// page asked for; a day typed on a change is sent; with the exposure
// refused the currency is the limit's, and with neither the amount is
// sent as typed for the API to judge.
func TestCustomerEdgesStubbed(t *testing.T) {
	t.Parallel()
	id, company := uuid.New(), uuid.New()
	limit := stubLimit(id, company, gen.OptUUID{})
	ls := &limitStub{limit: &limit}
	changes := gen.CreditLimitChangePage{Items: []gen.CreditLimitChange{}}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                   answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/legal-entities":       answer(200, `{"items":[]}`),
		"GET /v1/principal-names":      answer(200, `{"items":[]}`),
		"GET /v1/credit-exposure":      answer(422, problemJSON(422, "ledger.no_exchange_rate")),
		"GET /v1/credit-limits":        ls.limits(t),
		"GET /v1/credit-limit-changes": answerOf(t, &changes),
		"PATCH /v1/credit-limits/":     ls.record(t, 200, limit),
		"POST /v1/credit-limits":       ls.record(t, 201, limit),
	}}
	_, b, token := stubStack(t, st)
	path := ui.CustomerCreditLimitPath(id.String())
	form := func(values ...string) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, ui.FieldCompany: {company.String()}, ui.FieldIfMatch: {`"3"`}}
		for i := 0; i+1 < len(values); i += 2 {
			v.Set(values[i], values[i+1])
		}
		return v
	}
	for name, r := range map[string]response{
		"the customer":   b.get(customerPath(id)),
		"the form":       b.get(ui.NewCustomerPath),
		"the form sent":  b.do(http.MethodPost, ui.NewCustomerPath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
		"the limit":      b.get(path),
		"the limit sent": b.do(http.MethodPost, path, form(ui.FieldLimitAmount, "1")),
	} {
		status(t, name+" with the API down", r, http.StatusServiceUnavailable)
	}
	if len(ls.sent) != 0 {
		t.Errorf("the API down: sent %v", ls.sent)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(customerPerms...))
	holds(t, "no company", b.get(path).page(t).mainText(), "A customer has one credit limit in each company.")
	st.routes["GET /v1/legal-entities"] = answer(500, problemJSON(500, "platform.internal"))
	holds(t, "the companies unread", b.get(path).page(t).mainText(), "A customer has one credit limit in each company.")
	b.get(ui.CustomerCreditLimitIn(id.String(), company.String()) + "&changes_page=c2")
	if got := st.queries[len(st.queries)-1]; got.Get("page_token") != "c2" {
		t.Errorf("the changes' page: got %v, want page c2", got)
	}
	r := b.do(http.MethodPost, path, form(ui.FieldLimitAmount, "4000", ui.FieldLimitTo, "2027-03-31"))
	if r.status != http.StatusSeeOther {
		t.Fatalf("a change with the exposure refused: got %d: %s", r.status, r.body)
	}
	want := fmt.Sprintf(`PATCH /v1/credit-limits/%s "3" `, limit.ID)
	if len(ls.sent) != 1 || !strings.HasPrefix(ls.sent[0], want) || !strings.HasSuffix(ls.sent[0], `{"limit":{"amount":"4000.00","currency":"EUR"},"valid_to":"2027-03-31"}`) {
		t.Errorf("a change with the exposure refused: sent %v", ls.sent)
	}
	ls.limit = nil
	b.do(http.MethodPost, path, form(ui.FieldLimitAmount, "4000"))
	if len(ls.sent) != 2 || !strings.Contains(ls.sent[1], `"limit":{"amount":"4000","currency":""}`) {
		t.Errorf("a first limit with no currency known: sent %v", ls.sent[1:])
	}
}
