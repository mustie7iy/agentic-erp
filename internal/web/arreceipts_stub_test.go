package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// incomingJSON is an incoming payment of company 2000 to customer C4711
// in the status, of EUR 50.00 with one item of 40.00, a credit of 10.00
// left on account still open when open, and its reset when reset.
func incomingJSON(id, company, statement uuid.UUID, status string, open bool) string {
	u := uuid.NewString
	extra := ""
	if open {
		extra = fmt.Sprintf(`,"on_account":{"amount":%s,"open_amount":%s}`, moneyJSON("10.00"), moneyJSON("10.00"))
	} else {
		extra = fmt.Sprintf(`,"on_account":{"amount":%s,"open_amount":%s}`, moneyJSON("10.00"), moneyJSON("0.00"))
	}
	if status == "reset" {
		extra += fmt.Sprintf(`,"reset":{"reason":"Wrong invoice","journal_entry_id":%q,"journal_entry_year":2026,"journal_entry_number":"100000011",
			"created_at":"2026-04-20T10:00:00Z","created_by":%q}`, u(), u())
	}
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-04-18T10:00:00Z","created_by":%q,"updated_at":"2026-04-18T10:00:00Z",
		"document_number":"IP100000","status":%q,"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","customer_id":%q,
		"customer_number":"C4711","customer_name":"Northwind Traders","customers":[],"posting_date":"2026-04-18","currency":"EUR","amount":%s,
		"difference":%s,"cash_discount":%s,"applications":[],"receipt_journal_entry_id":%q,"receipt_journal_entry_year":2026,
		"receipt_journal_entry_number":"100000007","receipt_account_id":%q,"receipt_account_number":"103000","receipt_account_name":"Bank incoming",
		"receipt_bank_statement_id":%q,"receipt_bank_statement_ref":"R1","receipt_bank_statement_line_no":1,"journal_entry_id":%q,"journal_entry_year":2026,
		"journal_entry_number":"100000009","bad_debt_recharges":[],"items":[{"item_no":1,"application_no":0,"customer_id":%q,"customer_number":"C4711",
		"customer_name":"Northwind Traders","fiscal_year":2026,"journal_entry_id":%q,"line_no":1,"journal_entry_number":"100000001","reference":"AR-2026-118",
		"amount":%s,"item_amount":%s}]%s}`,
		id, u(), status, company, u(), moneyJSON("50.00"), moneyJSON("0.00"), moneyJSON("0.00"), u(), u(), statement, u(), u(), u(),
		moneyJSON("40.00"), moneyJSON("40.00"), extra)
}

// unappliedJSON is a receipt of company waiting since 17 April: entry,
// EUR 40.00 on 103000 of house bank MAIN, posted by statement's line 1
// (none when statement is nil).
func unappliedJSON(entry, company, statement uuid.UUID) string {
	line := ""
	if statement != uuid.Nil {
		line = fmt.Sprintf(`,"bank_statement_id":%q,"bank_statement_ref":"R1","bank_statement_line_no":1`, statement)
	}
	return fmt.Sprintf(`{"journal_entry_id":%q,"journal_entry_year":2026,"journal_entry_number":"100000007","text":"Bank statement R1 line 1",
		"legal_entity_id":%q,"posting_date":"2026-04-17","amount":%s,"account_id":%q,"account_number":"103000","account_name":"Bank incoming",
		"house_bank_code":"MAIN"%s}`, entry, company, moneyJSON("40.00"), uuid.New(), line)
}

// TestArReceiptListsStubbed: the incoming payments' list and the
// receipts to apply from a stub behind the real sign-in: a page of a
// company's payments with a next page, one reset; a company that is no
// id; each list refused or unavailable; the receipts of the first
// company, each linked to its statement and, for a person who may apply,
// to the form; a receipt without a statement line.
func TestArReceiptListsStubbed(t *testing.T) {
	t.Parallel()
	company, payment, statement, entry := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	routes := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":             answer(200, meJSON(perms...)),
			"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/incoming-payments": answer(200, `{"items":[`+incomingJSON(payment, company, statement, "applied", false)+`,`+
				incomingJSON(uuid.New(), company, statement, "reset", false)+`],"next_page_token":"p2"}`),
			"GET /v1/unapplied-receipts": answer(200, `{"items":[`+unappliedJSON(entry, company, statement)+`,`+unappliedJSON(uuid.New(), company, uuid.Nil)+
				`],"next_page_token":"u2"}`),
		}
	}
	st := &stubbed{routes: routes(permReadReceivables, permReadCompanies, permApplyArReceipts, permReadEntries, permReadStatements)}
	_, b, _ := stubStack(t, st)
	r := b.get("/receipts?legal_entity_id=" + company.String() + "&page=p1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Incoming payments", "IP100000 2026-04-18 2000 Acme GmbH Northwind Traders C4711 50.00 EUR Applied", "Reset")
	if want := "/receipts?legal_entity_id=" + company.String() + "&page=p2"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": company.String(), "page_token": "p1", "page_size": "25", "order_by": "posting_date desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listIncomingPayments %s: got %q, want %q", name, got, want)
		}
	}
	if !linked(l, arReceiptPath(payment)) || !linked(l, "/receipts/unapplied?legal_entity_id="+company.String()) {
		t.Error("the list: got no link to the payment or to the receipts to apply")
	}
	status(t, "a company that is no id", b.get("/receipts?legal_entity_id=x"), http.StatusBadRequest)

	u := b.get("/receipts/unapplied?page=u1")
	status(t, "the receipts", u, http.StatusOK)
	up := u.page(t)
	holds(t, "the receipts", up.mainText(), "Receipts to apply", "100000007 2026-04-17 Bank statement R1 line 1 MAIN R1, line 1 40.00 EUR Apply")
	asked = st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": company.String(), "page_token": "u1", "page_size": "25", "order_by": "posting_date desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listUnappliedReceipts %s: got %q, want %q", name, got, want)
		}
	}
	apply := "/receipts/new?" + url.Values{"legal_entity_id": {company.String()}, "receipt": {entry.String()}, "receipt_date": {"2026-04-17"}}.Encode()
	if !linked(up, apply) || !linked(up, statementPath(statement)) {
		t.Errorf("the receipt: got no link to the form %q or to its statement", apply)
	}
	if want := "/receipts/unapplied?legal_entity_id=" + company.String() + "&page=u2"; nextPageOf(up, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(up, 0), want)
	}

	st.routes = routes(permReadReceivables)
	if linked(b.get("/receipts/unapplied?legal_entity_id="+company.String()).page(t), apply) {
		t.Error("a person who may not apply: got the way to the form, want none")
	}
	status(t, "no company", b.get("/receipts/unapplied"), http.StatusBadRequest)

	for name, tc := range map[string]struct {
		path   string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"the list refused":         {"/receipts", "GET /v1/incoming-payments", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The incoming payments could not be shown"},
		"the list unavailable":     {"/receipts", "GET /v1/incoming-payments", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"the receipts refused":     {"/receipts/unapplied?legal_entity_id=" + company.String(), "GET /v1/unapplied-receipts", answer(409, problemJSON(409, "config.not_bootstrapped")), 409, "The receipts to apply could not be shown"},
		"the receipts unavailable": {"/receipts/unapplied?legal_entity_id=" + company.String(), "GET /v1/unapplied-receipts", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, the list":       {"/receipts", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, the receipts":   {"/receipts/unapplied", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := routes(permReadReceivables)
			rs[tc.route] = tc.answer
			_, b, _ := stubStack(t, &stubbed{routes: rs})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestArReceiptPageStubbed: a payment's page: its facts, the receipt's
// statement line, the items paid, the reset offered to a person who may
// apply with the payment's ETag, and the way to apply its credit still
// open; a reset payment with its reason and no form; a payment not
// found, refused or no id.
func TestArReceiptPageStubbed(t *testing.T) {
	t.Parallel()
	company, payment, statement := uuid.New(), uuid.New(), uuid.New()
	routes := func(status string, open bool, perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me": answer(200, meJSON(perms...)),
			"GET /v1/incoming-payments/": func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", `"2"`)
				answer(200, incomingJSON(payment, company, statement, status, open))(w, r)
			},
		}
	}
	_, b, _ := stubStack(t, &stubbed{routes: routes("applied", true, permReadReceivables, permApplyArReceipts, permReadEntries, permReadStatements)})
	r := b.get(arReceiptPath(payment) + "?done=applied")
	status(t, "a payment", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a payment", p.mainText(), "Incoming payment IP100000", "Applied", "The receipt is applied.", "Company 2000 Acme GmbH", "Left on account 10.00 EUR",
		"Still open on account 10.00 EUR", "R1, line 1", "100000001 Northwind Traders C4711 AR-2026-118 40.00 EUR 40.00 EUR", "Reset the payment")
	if got := field(formTo(p, arReceiptPath(payment)+"/reset"), "if_match"); got != `"2"` {
		t.Errorf("the reset's If-Match: got %q, want the payment's ETag", got)
	}
	if !linked(p, arReceiptPath(payment)+"/apply") || !linked(p, statementPath(statement)) {
		t.Error("the payment: got no way to apply its credit or to its statement")
	}

	_, b, _ = stubStack(t, &stubbed{routes: routes("reset", false, permReadReceivables, permApplyArReceipts, permReadEntries)})
	reset := b.get(arReceiptPath(payment)).page(t)
	holds(t, "a reset payment", reset.mainText(), "Reset", "Wrong invoice", "Show the reversal in the journal", "the receipt waits to be applied again")
	if formTo(reset, arReceiptPath(payment)+"/reset") != nil || linked(reset, arReceiptPath(payment)+"/apply") {
		t.Error("a reset payment: got the reset or the credit's form, want neither")
	}

	_, b, _ = stubStack(t, &stubbed{routes: routes("applied", true, permReadReceivables)})
	if read := b.get(arReceiptPath(payment)).page(t); formTo(read, arReceiptPath(payment)+"/reset") != nil || linked(read, arReceiptPath(payment)+"/apply") {
		t.Error("a person who may only read: got the reset or the credit's form, want neither")
	}
	rr := b.get(arReceiptPath(payment))
	read := rr.page(t)
	holds(t, "a person who may read no entry or statement", read.mainText(), "100000007", "R1, line 1", "100000001")
	if linked(read, statementPath(statement)) || strings.Contains(rr.body, `href="/journal/entries/`) {
		t.Error("a person who may read no entry or statement: got a link to one, want their numbers alone")
	}
	status(t, "a payment that is no id", b.get("/receipts/x"), http.StatusNotFound)

	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		status int
		says   string
	}{
		"refused":     {answer(403, problemJSON(403, "identity.permission_missing")), 403, "The incoming payment could not be shown"},
		"not found":   {answer(404, problemJSON(404, "request.not_found")), 404, ""},
		"unavailable": {answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := routes("applied", true, permReadReceivables)
			rs["GET /v1/incoming-payments/"] = tc.answer
			_, b, _ := stubStack(t, &stubbed{routes: rs})
			r := b.get(arReceiptPath(payment))
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
	rs := routes("applied", true, permReadReceivables)
	rs["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ = stubStack(t, &stubbed{routes: rs})
	status(t, "who am I, unavailable", b.get(arReceiptPath(payment)), http.StatusServiceUnavailable)
}

// arFormRoutes are the new payment's form's answers: the receipt among
// the company's of its day, customer C4711, and a page of its items with
// a next page.
func arFormRoutes(company, receipt, statement, entry, customer uuid.UUID, perms ...string) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(perms...)),
		"GET /v1/unapplied-receipts": answer(200, `{"items":[`+unappliedJSON(uuid.New(), company, uuid.Nil)+`,`+unappliedJSON(receipt, company, statement)+`]}`),
		"GET /v1/business-partners":  answer(200, `{"items":[`+partnerJSON(customer, "C4711", "Northwind Traders")+`]}`),
		"GET /v1/open-items":         answer(200, clearableJSON(company, uuid.New(), entry, customer, "t2")),
	}
}

// TestNewArReceiptStubbed: the form's states from a stub: the receipt
// found among its company's of its day and the customer's items listed
// with a next page; the receipt applied meanwhile; an address that is
// not a receipt's; a customer no one has, one that may not or could not
// be looked up; the items or the receipts refused; a person who may not
// apply, read nothing.
func TestNewArReceiptStubbed(t *testing.T) {
	t.Parallel()
	company, receipt, statement, entry, customer := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadReceivables, permApplyArReceipts, permReadSuppliers, permReadEntries}
	base := url.Values{"legal_entity_id": {company.String()}, "receipt": {receipt.String()}, "receipt_date": {"2026-04-17"}}
	path := func(extra url.Values) string {
		q := url.Values{}
		for k, v := range base {
			q[k] = v
		}
		for k, v := range extra {
			q[k] = v
		}
		return "/receipts/new?" + q.Encode()
	}
	st := &stubbed{routes: arFormRoutes(company, receipt, statement, entry, customer, perms...)}
	_, b, _ := stubStack(t, st)
	r := b.get(path(url.Values{"customer": {"C4711"}, "page": {"t1"}}))
	status(t, "the customer's items", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the customer's items", p.mainText(), "Apply a receipt", "Receipt 100000007", "40.00 EUR", "R1, line 1", "1900000001 C4711 Northwind Traders INV-1")
	offered, _ := itemBoxes(p)
	if len(offered) != 2 || offered[0] != "2026:"+entry.String()+":1" {
		t.Errorf("the items offered: got %v, want both", offered)
	}
	f := formTo(p, "/receipts/new")
	for name, want := range map[string]string{"legal_entity_id": company.String(), "receipt": receipt.String(), "receipt_date": "2026-04-17", "customer": "C4711",
		"page": "t1", "date": ""} {
		if got := field(f, name); got != want {
			t.Errorf("the form's %s: got %q, want %q", name, got, want)
		}
	}
	if want := path(url.Values{"customer": {"C4711"}, "page": {"t2"}}); nextPageOf(p, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(p, 0), want)
	}
	for _, q := range st.queries {
		if q.Has("posting_date_from") && (q.Get("posting_date_from") != "2026-04-17" || q.Get("posting_date_to") != "2026-04-17" || q.Get("page_size") != "500") {
			t.Errorf("listUnappliedReceipts: got %v, want the receipt's day on the largest page", q)
		}
		if q.Has("partner_id") && q.Get("partner_id") != customer.String() {
			t.Errorf("listOpenItems: got partner %q, want the customer's", q.Get("partner_id"))
		}
	}
	plain := b.get(path(nil))
	status(t, "no customer yet", plain, http.StatusOK)
	holds(t, "no customer yet", plain.page(t).mainText(), "Enter the customer's number to list its open items.")

	for name, tc := range map[string]struct {
		path   string
		change func(routes map[string]http.HandlerFunc)
		status int
		says   string
	}{
		"applied meanwhile": {path(nil), func(rs map[string]http.HandlerFunc) { rs["GET /v1/unapplied-receipts"] = answer(200, `{"items":[]}`) }, 404,
			"This receipt no longer waits to be applied"},
		"no receipt's address": {"/receipts/new?receipt=x", func(map[string]http.HandlerFunc) {}, 400, "A filter in the address is not valid."},
		"a customer no one has": {path(url.Values{"customer": {"C9"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
		}, 422, "No business partner has this number."},
		"the lookup refused": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/business-partners"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 422, "You may not look this up"},
		"the lookup failed": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/business-partners"] = answer(500, problemJSON(500, "platform.internal"))
		}, 422, "The business partner could not be looked up."},
		"no permission to look up": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadReceivables, permApplyArReceipts))
		}, 422, "You may not look this up"},
		"no items": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) { rs["GET /v1/open-items"] = answer(200, `{"items":[]}`) }, 200,
			"The customer has no open items in this company."},
		"the items refused": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/open-items"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 403, "The open items could not be shown"},
		"the items unavailable": {path(url.Values{"customer": {"C4711"}}), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/open-items"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"the receipts refused": {path(nil), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/unapplied-receipts"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 403, "The receipts to apply could not be shown"},
		"the receipts unavailable": {path(nil), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/unapplied-receipts"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"who am I, unavailable": {path(nil), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"may not apply": {path(nil), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadReceivables))
			rs["GET /v1/unapplied-receipts"] = answer(500, problemJSON(500, "platform.internal")) // never read
		}, 403, "You cannot apply incoming payments"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := arFormRoutes(company, receipt, statement, entry, customer, perms...)
			tc.change(routes)
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestCreateArReceiptStubbed: what is sent from the form: the items
// ticked as the API's references with the customer looked up, the
// receipt, the date and on-account choice and the form's key; the
// payment made, its page; a form that is not the page's; nothing chosen
// or a date that is none, said before any call; the API's refusal, said
// in the form's words with the choice kept; a person who may not apply.
func TestCreateArReceiptStubbed(t *testing.T) {
	company, receipt, statement, entry, customer, made := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadReceivables, permApplyArReceipts, permReadSuppliers, permReadEntries}
	var sent string
	routes := arFormRoutes(company, receipt, statement, entry, customer, perms...)
	routes["POST /v1/incoming-payments"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
		sent = r.Header.Get("Idempotency-Key") + " " + string(body)
		answer(201, incomingJSON(made, company, statement, "applied", false))(w, r)
	}
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	item, key := "2026:"+entry.String()+":1", uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {company.String()}, "receipt": {receipt.String()},
			"receipt_date": {"2026-04-17"}, "customer": {"C4711"}, "date": {"2026-04-18"}, "item": {item}, "on_account": {"on"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, "/receipts/new", form(nil))
	if done.status != http.StatusSeeOther || done.location() != arReceiptPath(made)+"?done=applied" {
		t.Errorf("applied: got %d to %q, want the payment's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"legal_entity_id":"`+company.String()+`"`, `"customer_id":"`+customer.String()+`"`,
		`"receipt_journal_entry_id":"`+receipt.String()+`"`, `"posting_date":"2026-04-18"`, `"journal_entry_id":"`+entry.String()+`"`, `"on_account":true`)

	for name, change := range map[string]url.Values{"no key": {"idempotency_key": {"x"}}, "no receipt": {"receipt": {"x"}}, "no item of the form's": {"item": {"x"}},
		"no customer": {"customer": {""}}} {
		status(t, name, b.do(http.MethodPost, "/receipts/new", form(change)), http.StatusBadRequest)
	}
	missing := b.do(http.MethodPost, "/receipts/new", form(url.Values{"date": {"18 April"}, "item": nil, "on_account": nil}))
	status(t, "nothing chosen, no date", missing, http.StatusUnprocessableEntity)
	holds(t, "nothing chosen, no date", missing.page(t).mainText(), "Choose the items paid, or leave the receipt", "Enter the posting date as year-month-day")
	routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	unknown := b.do(http.MethodPost, "/receipts/new", form(nil))
	status(t, "a customer no one has", unknown, http.StatusUnprocessableEntity)
	holds(t, "a customer no one has", unknown.page(t).mainText(), "No business partner has this number.")
	routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(customer, "C4711", "Northwind Traders")+`]}`)

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"not balanced":    {422, "ledger.clearing_not_balanced", "more than the company's payment tolerance"},
		"applied already": {409, "receivables.receipt_already_applied", "An incoming payment applied this receipt meanwhile"},
		"nothing left":    {422, "receivables.nothing_left_on_account", "nothing is left for the customer's account"},
		"a code unknown":  {422, "ledger.new_rule", "Stubbed"},
	} {
		t.Run(name, func(t *testing.T) {
			routes["POST /v1/incoming-payments"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, "/receipts/new", form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The receipt was not applied", tc.says, tc.code)
			if _, ticked := itemBoxes(p); len(ticked) != 1 || ticked[0] != item {
				t.Errorf("the choice after the refusal: got %v ticked, want %q kept", ticked, item)
			}
			if got := field(formTo(p, "/receipts/new"), "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	routes["POST /v1/incoming-payments"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, "/receipts/new", form(nil)), http.StatusServiceUnavailable)
	routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables))
	barred := b.do(http.MethodPost, "/receipts/new", form(nil))
	status(t, "may not apply", barred, http.StatusForbidden)
	holds(t, "may not apply", barred.page(t).mainText(), "You cannot apply incoming payments")
	routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, "/receipts/new", form(nil)), http.StatusServiceUnavailable)
}

// TestArReceiptResetStubbed: the reset sends the reason with the page's
// ETag and the form's key; done, the page says so; a reason missing or
// too long, said before any call; the API's refusal, said with the
// reason kept; a form that is not the page's.
func TestArReceiptResetStubbed(t *testing.T) {
	t.Parallel()
	company, payment, statement := uuid.New(), uuid.New(), uuid.New()
	var sent string
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadReceivables, permApplyArReceipts)),
		"GET /v1/incoming-payments/": answer(200, incomingJSON(payment, company, statement, "applied", false)),
		"POST /v1/incoming-payments/": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
			sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
			answer(200, incomingJSON(payment, company, statement, "reset", false))(w, r)
		},
	}
	_, b, token := stubStack(t, &stubbed{routes: routes})
	key, action := uuid.NewString(), arReceiptPath(payment)+"/reset"
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"2"`}, "comment": {reason}}
	}
	done := b.do(http.MethodPost, action, form("Applied to the wrong invoice."))
	if done.status != http.StatusSeeOther || done.location() != arReceiptPath(payment)+"?done=reset" {
		t.Errorf("reset: got %d to %q, want the payment's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, "/v1/incoming-payments/"+payment.String()+":reset", `"2"`, key, `"reason":"Applied to the wrong invoice."`)
	for name, tc := range map[string]struct {
		reason string
		says   string
	}{
		"no reason":         {" ", "Enter the reason."},
		"a reason too long": {strings.Repeat("x", 201), "A text has at most 200 characters."},
	} {
		r := b.do(http.MethodPost, action, form(tc.reason))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
	}
	routes["POST /v1/incoming-payments/"] = answer(409, problemJSON(409, "receivables.applications_in_force"))
	refused := b.do(http.MethodPost, action, form("Wrong invoice"))
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The payment was not reset", "Undo those applications first.")
	if !strings.Contains(refused.body, "Wrong invoice") {
		t.Error("the reason after the refusal: got it dropped, want it kept")
	}
	status(t, "no If-Match", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}, "idempotency_key": {key}, "comment": {"x"}}), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/receipts/x/reset", form("x")), http.StatusNotFound)
	routes["POST /v1/incoming-payments/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, action, form("x")), http.StatusServiceUnavailable)
	routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, action, form("x")), http.StatusServiceUnavailable)
}

// TestArReceiptApplyStubbed: the form applying a payment's credit on
// account lists the customer's items with a next page; a payment that
// left nothing on account has none; a person who may not apply reads
// nothing; what is sent; nothing chosen; the API's refusal.
func TestArReceiptApplyStubbed(t *testing.T) {
	t.Parallel()
	company, payment, statement, entry := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadReceivables, permApplyArReceipts, permReadEntries)),
		"GET /v1/incoming-payments/": answer(200, incomingJSON(payment, company, statement, "applied", true)),
		"GET /v1/open-items":         answer(200, clearableJSON(company, uuid.New(), entry, uuid.New(), "t2")),
		"POST /v1/incoming-payments/": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
			sent = r.URL.Path + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
			answer(201, incomingJSON(payment, company, statement, "applied", false))(w, r)
		},
	}
	_, b, token := stubStack(t, &stubbed{routes: routes})
	path := arReceiptPath(payment) + "/apply"
	r := b.get(path + "?page=t1")
	status(t, "the form", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the form", p.mainText(), "Apply the credit on account", "IP100000", "Still open on account 10.00 EUR", "1900000001")
	if want := path + "?page=t2"; nextPageOf(p, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(p, 0), want)
	}
	item, key := "2026:"+entry.String()+":1", uuid.NewString()
	form := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "item": {item}, "date": {""}}
	done := b.do(http.MethodPost, path, form)
	if done.status != http.StatusSeeOther || done.location() != arReceiptPath(payment)+"?done=applied" {
		t.Errorf("applied: got %d to %q, want the payment's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, "/v1/incoming-payments/"+payment.String()+"/applications", key, `"journal_entry_id":"`+entry.String()+`"`)
	if strings.Contains(sent, "posting_date") {
		t.Errorf("what was sent: got %q, want no posting date (the company's today)", sent)
	}
	none := b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {key}, "on_account": {"on"}})
	status(t, "nothing chosen", none, http.StatusUnprocessableEntity)
	holds(t, "nothing chosen", none.page(t).mainText(), "Choose the items paid")
	status(t, "no item of the form's", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {key}, "item": {"x"}}), http.StatusBadRequest)
	status(t, "no key", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "item": {item}}), http.StatusBadRequest)
	status(t, "no id", b.get("/receipts/x/apply"), http.StatusNotFound)
	status(t, "no id, sent", b.do(http.MethodPost, "/receipts/x/apply", form), http.StatusNotFound)
	routes["POST /v1/incoming-payments/"] = answer(409, problemJSON(409, "receivables.no_credit_on_account"))
	refused := b.do(http.MethodPost, path, form)
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The credit was not applied", "Nothing this payment left on account is still open.")
	routes["POST /v1/incoming-payments/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, path, form), http.StatusServiceUnavailable)

	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"nothing on account": {"GET /v1/incoming-payments/", answer(200, strings.Replace(incomingJSON(payment, company, statement, "applied", true),
			`,"on_account":`, `,"x":`, 1)), 404, ""},
		"the payment refused":   {"GET /v1/incoming-payments/", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The incoming payment could not be shown"},
		"the items refused":     {"GET /v1/open-items", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The open items could not be shown"},
		"the items unavailable": {"GET /v1/open-items", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"may not apply":         {"GET /v1/me", answer(200, meJSON(permReadReceivables)), 403, "You cannot apply incoming payments"},
		"who am I":              {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := map[string]http.HandlerFunc{}
			for k, v := range routes {
				rs[k] = v
			}
			rs[tc.route] = tc.answer
			_, b, token := stubStack(t, &stubbed{routes: rs})
			r := b.get(path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
			if name == "may not apply" || name == "who am I" {
				status(t, name+", sent", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {key}, "item": {item}}), tc.status)
			}
		})
	}
}
