package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// refundOf is a refund of company 2000 to customer BP1 of the credit
// memo CI100001's EUR 40.00, in the status: paid by run PR1 with its
// entry when paid, with its reason when cancelled.
func refundOf(id, memo uuid.UUID, status string) *gen.CustomerRefund {
	f := &gen.CustomerRefund{ID: id, Version: 1, CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"),
		DocumentNumber: "RF000001", Status: status, LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: uuid.New(), CustomerNumber: "BP1", CustomerName: "Northwind Traders", Amount: eur("40.00"), RequestedOn: dayAt("2026-06-01"),
		CustomerInvoiceID: gen.NewOptUUID(memo), CustomerInvoiceNumber: gen.NewOptString("CI100001"),
		Items: []gen.CustomerRefundItem{{FiscalYear: 2026, JournalEntryID: uuid.New(), JournalEntryNumber: "1800000002", LineNo: 2, Amount: eur("40.00"),
			PostingDate: dayAt("2026-05-30")}}}
	switch status {
	case "paid":
		f.PaymentMethod, f.Reference = gen.NewOptString("T"), gen.NewOptString("CI100001")
		f.PaymentRunID, f.PaymentRunNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("PR000007")
		f.JournalEntryID, f.JournalEntryNumber, f.PaidOn = gen.NewOptUUID(uuid.New()), gen.NewOptString("1500000009"), gen.NewOptDate(dayAt("2026-06-05"))
	case "cancelled":
		f.CancelReason = gen.NewOptString("Customer asked to keep the credit")
	}
	return f
}

// refundStub is the API of a credit controller who reads and asks for
// refunds: the companies, a page of refunds with a next one, and the
// refund as one.
func refundStub(t *testing.T, one *gen.CustomerRefund, perms ...string) *stubbed {
	t.Helper()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(perms...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(collectionCompany, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/customer-refunds": answerOf(t, &gen.CustomerRefundPage{Items: []gen.CustomerRefund{*one, *refundOf(uuid.New(), uuid.New(), "paid")},
			NextPageToken: gen.NewOptString("t2")}),
		"GET /v1/customer-refunds/": taggedOf(t, `"1"`, one),
	}}
}

// refundEverything are the permissions of a credit controller who reads
// customers, runs and entries and asks for refunds.
var refundEverything = []string{permReadReceivables, permRequestRefunds, permReadSuppliers, permReadRuns, permReadEntries, permReadCompanies}

// TestCustomerRefundsStubbed: the refunds' list shows each refund linked
// to its page with a next page keeping the status; a company that is no
// id is said; the API's refusal is said.
func TestCustomerRefundsStubbed(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	st := refundStub(t, refundOf(id, uuid.New(), "requested"), refundEverything...)
	_, b, _ := stubStack(t, st)
	r := b.get(ui.CustomerRefundsPath + "?status=requested")
	status(t, "the refunds", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the refunds", p.mainText(), "Customer refunds", "RF000001", "Northwind Traders", "CI100001", "40.00 EUR", "Requested", "Paid")
	if !linked(p, refundPath(id)) {
		t.Error("the refunds: got no link to the refund's page")
	}
	if next := nextPageOf(p, 0); !strings.Contains(next, "page=t2") || !strings.Contains(next, "status=requested") {
		t.Errorf("the refunds' next page: got %q, want the token and the status", next)
	}
	wantAsked(t, "the refunds", st.asked("order_by"), map[string]string{"status": "requested", "order_by": "requested_on desc", "page_size": "25"})
	status(t, "a company that is no id", b.get(ui.CustomerRefundsPath+"?legal_entity_id=x"), http.StatusBadRequest)
	st.routes["GET /v1/customer-refunds"] = answer(403, problemJSON(403, "identity.permission_missing"))
	refused := b.get(ui.CustomerRefundsPath)
	status(t, "refused", refused, http.StatusForbidden)
	holds(t, "refused", refused.page(t).mainText(), "The refunds could not be listed")
	st.routes["GET /v1/customer-refunds"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.get(ui.CustomerRefundsPath), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.get(ui.CustomerRefundsPath), http.StatusServiceUnavailable)
}

// TestCustomerRefundStubbed: a requested refund's page offers its
// cancellation at the refund's ETag to a person who may ask for refunds,
// its memo, customer and entries linked; a paid refund names its run,
// entry and payment method, and offers nothing; a person who may only
// read sees no cancellation and no links to what they may not open; a
// refund not found, unavailable or no id.
func TestCustomerRefundStubbed(t *testing.T) {
	t.Parallel()
	id, memo := uuid.New(), uuid.New()
	one := refundOf(id, memo, "requested")
	_, b, _ := stubStack(t, refundStub(t, one, refundEverything...))
	r := b.get(refundPath(id) + "?done=requested")
	status(t, "a requested refund", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a requested refund", p.mainText(), "Customer refund", "RF000001", "The refund is requested", "Chosen by the payment run",
		"1800000002", "Cancel refund")
	if got := field(formTo(p, refundPath(id)+"/cancel"), "if_match"); got != `"1"` {
		t.Errorf("the cancellation's If-Match: got %q, want the refund's ETag", got)
	}
	for _, want := range []string{ui.ArInvoicePath(memo.String()), ui.CustomerPath(one.CustomerID.String()), entryPath(one.Items[0].JournalEntryID)} {
		if !linked(p, want) {
			t.Errorf("a requested refund: no link to %s", want)
		}
	}

	paid := refundOf(id, memo, "paid")
	_, b, _ = stubStack(t, refundStub(t, paid, refundEverything...))
	pp := b.get(refundPath(id)).page(t)
	holds(t, "a paid refund", pp.mainText(), "PR000007", "1500000009", "2026-06-05")
	if formTo(pp, refundPath(id)+"/cancel") != nil || !linked(pp, runPath(paid.PaymentRunID.Value)) || !linked(pp, entryPath(paid.JournalEntryID.Value)) {
		t.Error("a paid refund: want no cancellation, its run and its entry linked")
	}
	_, b, _ = stubStack(t, refundStub(t, refundOf(id, memo, "cancelled"), refundEverything...))
	holds(t, "a cancelled refund", b.get(refundPath(id)).page(t).mainText(), "Customer asked to keep the credit")

	_, b, _ = stubStack(t, refundStub(t, paid, permReadReceivables))
	rr := b.get(refundPath(id))
	ro := rr.page(t)
	holds(t, "a person who may only read", ro.mainText(), "PR000007", "1500000009", "Northwind Traders")
	if formTo(ro, refundPath(id)+"/cancel") != nil || linked(ro, ui.CustomerPath(paid.CustomerID.String())) || linked(ro, runPath(paid.PaymentRunID.Value)) ||
		strings.Contains(rr.body, `href="/journal/entries/`) {
		t.Error("a person who may only read: got a cancellation or a link they may not follow")
	}
	_, b, _ = stubStack(t, refundStub(t, one, permReadReceivables))
	if formTo(b.get(refundPath(id)).page(t), refundPath(id)+"/cancel") != nil {
		t.Error("a requested refund read by a person who may not ask for refunds: got the cancellation")
	}

	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		status int
	}{
		"not found":   {answer(404, problemJSON(404, "request.not_found")), 404},
		"refused":     {answer(403, problemJSON(403, "identity.permission_missing")), 403},
		"unavailable": {answer(503, problemJSON(503, "platform.unavailable")), 503},
	} {
		st := refundStub(t, one, refundEverything...)
		st.routes["GET /v1/customer-refunds/"] = tc.answer
		_, b, _ := stubStack(t, st)
		status(t, name, b.get(refundPath(id)), tc.status)
	}
	status(t, "no id", b.get(ui.CustomerRefundsPath+"/x"), http.StatusNotFound)
	st := refundStub(t, one, refundEverything...)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ = stubStack(t, st)
	status(t, "who am I, unavailable", b.get(refundPath(id)), http.StatusServiceUnavailable)
}

// TestCancelRefundStubbed: the cancellation sends the reason at the
// page's version and goes back to the refund saying so; no reason or one
// too long stays on the page; the API's refusal is said in the screen's
// words with the reason kept; a form without its version, a refund that
// is no id, the API or the person unavailable.
func TestCancelRefundStubbed(t *testing.T) {
	id := uuid.New()
	st := refundStub(t, refundOf(id, uuid.New(), "requested"), refundEverything...)
	var sent bodies
	st.routes["POST /v1/customer-refunds/"] = sent.answering(taggedOf(t, `"2"`, refundOf(id, uuid.New(), "cancelled")))
	_, b, token := stubStack(t, st)
	action, key := refundPath(id)+"/cancel", uuid.NewString()
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"1"`}, "comment": {reason}}
	}
	done := b.do(http.MethodPost, action, form("Customer asked to keep the credit"))
	if done.status != http.StatusSeeOther || done.location() != refundPath(id)+"?done=cancelled" {
		t.Errorf("cancelled: got %d to %q, want the refund's page", done.status, done.location())
	}
	holds(t, "what was sent", sent.last(), `"reason":"Customer asked to keep the credit"`)
	for name, reason := range map[string]string{"no reason": " ", "a reason too long": strings.Repeat("x", 201)} {
		status(t, name, b.do(http.MethodPost, action, form(reason)), http.StatusUnprocessableEntity)
	}
	st.routes["POST /v1/customer-refunds/"] = answer(409, problemJSON(409, "receivables.refund_in_payment_run"))
	refused := b.do(http.MethodPost, action, form("Keep it"))
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The refund was not cancelled", "reject the run first", "Keep it")
	status(t, "no If-Match", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}, "idempotency_key": {key}, "comment": {"x"}}),
		http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, ui.CustomerRefundsPath+"/x/cancel", form("x")), http.StatusNotFound)
	st.routes["POST /v1/customer-refunds/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, action, form("x")), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, action, form("x")), http.StatusServiceUnavailable)
}

// TestRefundCreditMemoStubbed: a posted credit memo's page offers its
// refund to a person who may ask for one, at the memo's ETag; an invoice
// or a person who may not is offered none; asked, the person goes to the
// refund's page; the API's refusal is said on the memo's page.
func TestRefundCreditMemoStubbed(t *testing.T) {
	id, company, refund := uuid.New(), uuid.New(), uuid.New()
	memo := arInvoiceJSON(id, company, "credit_memo", "posted", arPostedExtra())
	perms := append([]string{permRequestRefunds}, arEverything...)
	st := arDocStub(perms, memo, `{"items":[]}`, `{"items":[]}`, company)
	st.routes["GET /v1/customer-invoices/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"2"`)
		answer(200, memo)(w, r)
	}
	var sent bodies
	st.routes["POST /v1/customer-invoices/"] = sent.answering(func(w http.ResponseWriter, r *http.Request) {
		answer(201, mrpBody(t, refundOf(refund, id, "requested")))(w, r)
	})
	_, b, token := stubStack(t, st)
	page := b.get(ui.ArInvoicePath(id.String())).page(t)
	action := ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceRefund)
	if got := field(formTo(page, action), "if_match"); got != `"2"` {
		t.Errorf("the refund's If-Match: got %q, want the memo's ETag", got)
	}
	done := arPost(b, token, action, url.Values{})
	if done.status != http.StatusSeeOther || done.location() != refundPath(refund)+"?done=requested" {
		t.Errorf("asked: got %d to %q, want the refund's page", done.status, done.location())
	}
	st.routes["POST /v1/customer-invoices/"] = answer(422, problemJSON(422, "receivables.nothing_to_refund"))
	refused := arPost(b, token, action, url.Values{})
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "The refund was not requested", "None of the credit is open any longer")
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, company, "invoice", "posted", arPostedExtra()))
	if formTo(b.get(ui.ArInvoicePath(id.String())).page(t), action) != nil {
		t.Error("an invoice: got a refund's form, want one on a credit memo alone")
	}
	status(t, "no id", arPost(b, token, ui.ArInvoiceActionPath("x", ui.ArInvoiceRefund), url.Values{}), http.StatusNotFound)
	_, b, _ = stubStack(t, arDocStub(arEverything, memo, `{"items":[]}`, `{"items":[]}`, company))
	if formTo(b.get(ui.ArInvoicePath(id.String())).page(t), action) != nil {
		t.Error("a person who may not ask for refunds: got the refund's form")
	}
}

// onAccountJSON is incomingJSON's payment with its credit on account
// named by its journal line, all of it open when open.
func onAccountJSON(id, company, statement uuid.UUID, open bool) string {
	left := "0.00"
	if open {
		left = "10.00"
	}
	return strings.Replace(incomingJSON(id, company, statement, "applied", true),
		fmt.Sprintf(`"on_account":{"amount":%s,"open_amount":%s}`, moneyJSON("10.00"), moneyJSON("10.00")),
		fmt.Sprintf(`"on_account":{"amount":%s,"open_amount":%s,"fiscal_year":2026,"journal_entry_id":%q,"journal_entry_number":"100000009","line_no":3}`,
			moneyJSON("10.00"), moneyJSON(left), uuid.New()), 1)
}

// shortJSON is incomingJSON's payment with its item paid short: EUR 5.00
// left open as a residual item.
func shortJSON(id, company, statement uuid.UUID) string {
	return strings.Replace(incomingJSON(id, company, statement, "applied", false), `"item_amount":`+moneyJSON("40.00"),
		`"item_amount":`+moneyJSON("40.00")+fmt.Sprintf(`,"residual":{"amount":%s,"reason":"PRICE","fiscal_year":2026,"journal_entry_id":%q,
		"journal_entry_number":"100000009","line_no":4}`, moneyJSON("5.00"), uuid.New()), 1)
}

// receiptStub answers the payment's page with doc at ETag "2".
func receiptStub(doc string, perms ...string) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(perms...)),
		"GET /v1/incoming-payments/": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"2"`)
			answer(200, doc)(w, r)
		},
	}}
}

// TestRefundOnAccountStubbed: a payment whose credit on account is all
// open offers its refund to a person who may ask; asked, the refund names
// the payment's company, customer and that one item, and the person goes
// to the refund's page; a credit applied meanwhile is said without
// asking; the API's refusal is said on the payment's page; a payment that
// cannot be read, one that is no id, a form without its key.
func TestRefundOnAccountStubbed(t *testing.T) {
	company, payment, statement, refund := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadReceivables, permRequestRefunds}
	st := receiptStub(onAccountJSON(payment, company, statement, true), perms...)
	var sent bodies
	st.routes["POST /v1/customer-refunds"] = sent.answering(func(w http.ResponseWriter, r *http.Request) {
		answer(201, mrpBody(t, refundOf(refund, uuid.New(), "requested")))(w, r)
	})
	_, b, token := stubStack(t, st)
	action := arReceiptPath(payment) + "/refund"
	if formTo(b.get(arReceiptPath(payment)).page(t), action) == nil {
		t.Fatal("a payment whose credit on account is open: got no refund's form")
	}
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"2"`}}
	done := b.do(http.MethodPost, action, form)
	if done.status != http.StatusSeeOther || done.location() != refundPath(refund)+"?done=requested" {
		t.Errorf("asked: got %d to %q, want the refund's page", done.status, done.location())
	}
	holds(t, "what was sent", sent.last(), `"legal_entity_id":"`+company.String()+`"`, `"line_no":3`, `"fiscal_year":2026`)
	st.routes["POST /v1/customer-refunds"] = answer(422, problemJSON(422, "receivables.refund_item_not_open"))
	refused := b.do(http.MethodPost, action, form)
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "The refund was not requested", "no longer open")
	status(t, "no key", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/receipts/x/refund", form), http.StatusNotFound)

	applied := receiptStub(onAccountJSON(payment, company, statement, false), perms...)
	_, b, token = stubStack(t, applied)
	form.Set("csrf_token", token)
	if formTo(b.get(arReceiptPath(payment)).page(t), action) != nil {
		t.Error("a payment whose credit was applied: got the refund's form")
	}
	gone := b.do(http.MethodPost, action, form)
	status(t, "applied meanwhile", gone, http.StatusConflict)
	holds(t, "applied meanwhile", gone.page(t).mainText(), "some of it was applied meanwhile")
	applied.routes["GET /v1/incoming-payments/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a payment not found", b.do(http.MethodPost, action, form), http.StatusNotFound)
	applied.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, action, form), http.StatusServiceUnavailable)

	_, b, _ = stubStack(t, receiptStub(onAccountJSON(payment, company, statement, true), permReadReceivables))
	if formTo(b.get(arReceiptPath(payment)).page(t), action) != nil {
		t.Error("a person who may not ask for refunds: got the refund's form")
	}
}

// TestShortDisputeStubbed: a payment that paid an item short offers a
// dispute case on it to a person who may open cases; opened, the case
// names the payment and its company, and the person goes to the case's
// page; no reason stays on the page; the API's refusal is said with the
// reason kept; a payment that cannot be read, no id, no key.
func TestShortDisputeStubbed(t *testing.T) {
	company, payment, statement, dispute := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadReceivables, permWriteDisputes}
	st := receiptStub(shortJSON(payment, company, statement), perms...)
	var sent bodies
	st.routes["POST /v1/dispute-cases"] = sent.answering(func(w http.ResponseWriter, r *http.Request) {
		answer(201, mrpBody(t, disputeOf(dispute, "open")))(w, r)
	})
	_, b, token := stubStack(t, st)
	action := arReceiptPath(payment) + "/dispute"
	if formTo(b.get(arReceiptPath(payment)).page(t), action) == nil {
		t.Fatal("a payment that paid short: got no dispute's form")
	}
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "comment": {reason}}
	}
	done := b.do(http.MethodPost, action, form("Price disputed"))
	if done.status != http.StatusSeeOther || done.location() != disputePath(dispute)+"?done=opened" {
		t.Errorf("opened: got %d to %q, want the case's page", done.status, done.location())
	}
	holds(t, "what was sent", sent.last(), `"incoming_payment_id":"`+payment.String()+`"`, `"legal_entity_id":"`+company.String()+`"`,
		`"reason":"Price disputed"`)
	status(t, "no reason", b.do(http.MethodPost, action, form(" ")), http.StatusUnprocessableEntity)
	st.routes["POST /v1/dispute-cases"] = answer(409, problemJSON(409, "collections.dispute_exists"))
	refused := b.do(http.MethodPost, action, form("Price disputed"))
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The dispute case was not opened", "already in another open dispute case", "Price disputed")
	status(t, "no key", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/receipts/x/dispute", form("x")), http.StatusNotFound)
	st.routes["GET /v1/incoming-payments/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a payment not found", b.do(http.MethodPost, action, form("x")), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, action, form("x")), http.StatusServiceUnavailable)

	_, b, _ = stubStack(t, receiptStub(shortJSON(payment, company, statement), permReadReceivables))
	if formTo(b.get(arReceiptPath(payment)).page(t), action) != nil {
		t.Error("a person who may not open cases: got the dispute's form")
	}
	_, b, _ = stubStack(t, receiptStub(incomingJSON(payment, company, statement, "applied", false), perms...))
	if formTo(b.get(arReceiptPath(payment)).page(t), action) != nil {
		t.Error("a payment paid in full: got the dispute's form")
	}
}

// TestDisputeOfAPaymentStubbed: a case opened on what a payment paid short
// names the payment, linked to its page for a person who may read
// receivables and not for one who may not.
func TestDisputeOfAPaymentStubbed(t *testing.T) {
	t.Parallel()
	id, payment := uuid.New(), uuid.New()
	c := disputeOf(id, "open")
	c.IncomingPaymentID, c.IncomingPaymentNumber = gen.NewOptUUID(payment), gen.NewOptString("1400000007")
	for name, tc := range map[string]struct {
		perms  []string
		linked bool
	}{
		"a receivables reader": {collectionPerms, true},
		"a dispute reader":     {[]string{permReadDisputes}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := collectionStub(tc.perms...)
			st.routes["GET /v1/dispute-cases/"+id.String()] = taggedOf(t, `"2"`, c)
			_, b, _ := stubStack(t, st)
			p := b.get("/disputes/" + id.String()).page(t)
			holds(t, name, p.mainText(), "1400000007")
			if got := linked(p, arReceiptPath(payment)); got != tc.linked {
				t.Errorf("%s: the payment linked %v, want %v", name, got, tc.linked)
			}
		})
	}
}
