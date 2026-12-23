package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The receivables documents (lane scrcoll) on the API's answers, from a
// stub behind the real sign-in: the down payments', refunds' and bad debt
// reliefs' lists and pages, the decisions on them, and their request
// forms, each answered as the contract says (a create with 201).
// (Customer documents: downpayments_test.go is the supplier's.)

// arDocPerms are every permission the documents' screens hide by.
var arDocPerms = append([]string{permReadReceivables, permRequestDownPayments, permRequestRefunds, permApplyArReceipts, permPostArInvoices},
	collRecPerms...)

// arDocIDs are the stub's documents.
var arDocIDs = struct{ downPayment, refund, relief, invoice, receipt, request uuid.UUID }{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(),
	uuid.New()}

// arDownPaymentOf is a down payment of BP1 in the status, its clearing in
// force when cleared.
func arDownPaymentOf(status string) *gen.CustomerDownPayment {
	d := &gen.CustomerDownPayment{ID: arDocIDs.downPayment, Version: 2, CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"),
		DocumentNumber: "DP-1", Status: status, LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: collRecIDs.customer, CustomerNumber: "BP1", CustomerName: "Southwind", Amount: eur("500.00"), TaxAmount: eur("0.00"),
		DueDate: dayAt("2026-07-15"), TaxCode: gen.NewOptString("Z0"), ReceiptJournalEntryID: gen.NewOptUUID(uuid.New()),
		ReceiptJournalEntryNumber: gen.NewOptString("1400000001"), PostingDate: gen.NewOptDate(dayAt("2026-06-10")), LeftAmount: gen.NewOptMoney(eur("200.00"))}
	if status == "cleared" {
		d.Clearings = []gen.CustomerDownPaymentClearing{{ID: uuid.New(), CustomerInvoiceID: arDocIDs.invoice, CustomerInvoiceNumber: "CI-9",
			Amount: eur("300.00"), TaxAmount: eur("0.00"), JournalEntryID: uuid.New(), JournalEntryYear: 2026, JournalEntryNumber: "1400000002",
			PostingDate: dayAt("2026-06-20"), Status: "active"}, {ID: uuid.New(), CustomerInvoiceID: arDocIDs.invoice, CustomerInvoiceNumber: "CI-8",
			Amount: eur("10.00"), TaxAmount: eur("0.00"), JournalEntryID: uuid.New(), JournalEntryYear: 2026, JournalEntryNumber: "1400000003",
			PostingDate: dayAt("2026-06-19"), Status: "reset", ReversalJournalEntryNumber: gen.NewOptString("1400000004")}}
	}
	return d
}

// arRefundOf is a refund of BP1 in the status, of a credit memo.
func arRefundOf(status string) *gen.CustomerRefund {
	return &gen.CustomerRefund{ID: arDocIDs.refund, Version: 2, CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"),
		DocumentNumber: "RF-1", Status: status, LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: collRecIDs.customer, CustomerNumber: "BP1", CustomerName: "Southwind", Amount: eur("75.00"), RequestedOn: dayAt("2026-06-05"),
		PaymentMethod: gen.NewOptString("T"), CustomerInvoiceID: gen.NewOptUUID(arDocIDs.invoice), CustomerInvoiceNumber: gen.NewOptString("CM-7"),
		Items: []gen.CustomerRefundItem{{FiscalYear: 2026, JournalEntryID: uuid.New(), JournalEntryNumber: "1800000007", LineNo: 1, Amount: eur("75.00"),
			PostingDate: dayAt("2026-06-04")}}}
}

// arReliefOf is a bad debt relief of invoice CI-9.
func arReliefOf() *gen.BadDebtRelief {
	return &gen.BadDebtRelief{ID: arDocIDs.relief, LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerInvoiceID: arDocIDs.invoice, CustomerInvoiceNumber: "CI-9", CustomerID: collRecIDs.customer, CustomerNumber: "BP1", CustomerName: "Southwind",
		DisputeCaseID: uuid.New(), WriteOffJournalEntryID: uuid.New(), WriteOffJournalEntryYear: 2026, WriteOffJournalEntryNumber: "1900000005",
		Currency: "EUR", WrittenOffAmount: eur("105.00"), TaxAmount: eur("5.00"), LocalWrittenOffAmount: eur("105.00"), LocalTaxAmount: eur("5.00"),
		TaxCode: "S5", PostingDate: dayAt("2026-06-25"), JournalEntryID: uuid.New(), JournalEntryYear: 2026, JournalEntryNumber: "1900000006",
		CreatedAt: dayAt("2026-06-25"), CreatedBy: uuid.New()}
}

// arDocsStub is collRecStub with the three kinds' lists and documents
// (the down payment in status), the receipts waiting, the customer's
// invoices and a credit memo request.
func arDocsStub(t *testing.T, status string, perms ...string) *stubbed {
	t.Helper()
	st := collRecStub(t, perms...)
	invoice := gen.CustomerInvoice{ID: arDocIDs.invoice, DocumentNumber: "CI-9", LegalEntityID: collectionCompany, CompanyCode: "2000",
		CompanyName: "Acme GmbH", CustomerID: collRecIDs.customer, CustomerNumber: "BP1", CustomerName: "Southwind", Kind: "invoice",
		InvoiceDate: dayAt("2026-06-01"), Currency: "EUR", NetAmount: eur("100.00"), TaxAmount: eur("5.00"), GrossAmount: eur("105.00"), Status: "posted",
		Version: 1, CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"), Items: []gen.CustomerInvoiceItem{}}
	for route, h := range map[string]http.HandlerFunc{
		"GET /v1/customer-down-payments": answerOf(t, &gen.CustomerDownPaymentPage{Items: []gen.CustomerDownPayment{*arDownPaymentOf("received")},
			NextPageToken: gen.NewOptString("d2")}),
		"GET /v1/customer-down-payments/": taggedOf(t, `"2"`, arDownPaymentOf(status)),
		"GET /v1/customer-refunds":        answerOf(t, &gen.CustomerRefundPage{Items: []gen.CustomerRefund{*arRefundOf("requested")}}),
		"GET /v1/customer-refunds/":       taggedOf(t, `"2"`, arRefundOf("requested")),
		"GET /v1/bad-debt-reliefs":        answerOf(t, &gen.BadDebtReliefPage{Items: []gen.BadDebtRelief{*arReliefOf()}}),
		"GET /v1/bad-debt-reliefs/":       answerOf(t, arReliefOf()),
		"GET /v1/unapplied-receipts": answerOf(t, &gen.UnappliedReceiptPage{Items: []gen.UnappliedReceipt{{LegalEntityID: collectionCompany,
			JournalEntryID: arDocIDs.receipt, JournalEntryNumber: "1400000009", PostingDate: dayAt("2026-06-09"), Amount: eur("500.00"),
			AccountNumber: "103000", AccountName: "Bank incoming", HouseBankCode: "MAIN"}}}),
		"GET /v1/customer-invoices": answerOf(t, &gen.CustomerInvoicePage{Items: []gen.CustomerInvoice{invoice}}),
		"GET /v1/credit-memo-requests": answerOf(t, &gen.CreditMemoRequestPage{Items: []gen.CreditMemoRequest{{ID: arDocIDs.request, Version: 4,
			DocumentNumber: "CMR-1", LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: collRecIDs.customer,
			CustomerNumber: "BP1", CustomerName: "Southwind", RequestDate: dayAt("2026-06-01"), Status: "posted", Currency: "EUR", NetAmount: eur("75.00"),
			CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"), Items: []gen.CreditMemoRequestItem{}}}}),
	} {
		st.routes[route] = h
	}
	return st
}

// TestArDocListsStubbed: each kind's list names its documents, links the
// area's other lists and the request's form, keeps the next page; a
// relief's list of one invoice; a filter that is no id; the API's
// refusal; a person who may only read is offered no form.
func TestArDocListsStubbed(t *testing.T) {
	st := arDocsStub(t, "requested", arDocPerms...)
	_, b, _ := stubStack(t, st)
	for kind, want := range map[string][]string{
		ui.ArDownPayments: {"Customer down payments", "DP-1", "Southwind", "500.00 EUR", "200.00 EUR", "2026-07-15"},
		ui.ArRefunds:      {"Customer refunds", "RF-1", "75.00 EUR", "Refund a credit memo request"},
		ui.ArReliefs:      {"Bad debt reliefs", "CI-9", "105.00 EUR", "5.00 EUR"},
	} {
		t.Run(kind, func(t *testing.T) {
			r := b.get(ui.ArDocListPath(kind, url.Values{ui.FieldStatus: {"requested"}}))
			status(t, kind, r, http.StatusOK)
			holds(t, kind, r.page(t).mainText(), want...)
			status(t, kind+" company no id", b.get(ui.ArDocListPath(kind, url.Values{ui.FieldCompany: {"x"}})), http.StatusBadRequest)
		})
	}
	if body := b.get(ui.CustomerDownPaymentsPath).body; !strings.Contains(body, "page=d2") || !strings.Contains(body, `href="/customer-down-payments/new`) {
		t.Error("the down payments: next page or the request's form not linked")
	}
	if !strings.Contains(b.get(ui.ArInvoicesPath).body, `href="/bad-debt-reliefs"`) {
		t.Error("the customer invoices: the reliefs not linked")
	}
	one := b.get(ui.ArDocListPath(ui.ArReliefs, url.Values{ui.FieldArInvoiceID: {arDocIDs.invoice.String()}}))
	if !strings.Contains(one.body, `name="customer_invoice_id" type="hidden" value="`+arDocIDs.invoice.String()) || !asked(st, "customer_invoice_id", arDocIDs.invoice.String()) {
		t.Error("the reliefs of one invoice: not asked, or the filter not kept")
	}
	status(t, "invoice no id", b.get(ui.ArDocListPath(ui.ArReliefs, url.Values{ui.FieldArInvoiceID: {"x"}})), http.StatusBadRequest)
	st.routes["GET /v1/customer-refunds"] = answer(403, problemJSON(403, "auth.permission_denied"))
	status(t, "refused", b.get(ui.CustomerRefundsPath), http.StatusForbidden)
	st.routes["GET /v1/customer-refunds"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.CustomerRefundsPath), http.StatusServiceUnavailable)
	_, rb, _ := stubStack(t, arDocsStub(t, "requested", permReadReceivables, permReadCompanies))
	if strings.Contains(rb.get(ui.CustomerDownPaymentsPath).body, `href="/customer-down-payments/new`) {
		t.Error("a person who may only read: offered the request's form")
	}
}

// TestArDocPagesStubbed: each kind's page; a down payment's decisions in
// each status, with the receipts and invoices to choose; a refund's
// cancellation; a page not found or no id; a person who may only read
// is offered none.
func TestArDocPagesStubbed(t *testing.T) {
	for name, c := range map[string]struct {
		kind, status string
		id           uuid.UUID
		want, not    []string
	}{
		"requested": {ui.ArDownPayments, "requested", arDocIDs.downPayment, []string{"Apply the receipt", "1400000009", "Cancel the down payment"},
			[]string{"Clear the down payment"}},
		"received": {ui.ArDownPayments, "received", arDocIDs.downPayment, []string{"Clear the down payment", "CI-9", "Reverse the down payment"},
			[]string{"Reverse the clearing"}},
		"cleared": {ui.ArDownPayments, "cleared", arDocIDs.downPayment, []string{"Reverse the clearing", "1400000002", "1400000004", "300.00 EUR"},
			[]string{"Clear the down payment"}},
		"refund": {ui.ArRefunds, "", arDocIDs.refund, []string{"Cancel the refund", "CM-7", "1800000007", "Southwind"}, nil},
		"relief": {ui.ArReliefs, "", arDocIDs.relief, []string{"CI-9", "1900000005", "1900000006", "S5", "105.00 EUR"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, _ := stubStack(t, arDocsStub(t, c.status, arDocPerms...))
			text := b.get(ui.ArDocPath(c.kind, c.id.String())).page(t).mainText()
			holds(t, name, text, c.want...)
			for _, not := range c.not {
				if strings.Contains(text, not) {
					t.Errorf("%s: got %q offered", name, not)
				}
			}
		})
	}
	st := arDocsStub(t, "requested", arDocPerms...)
	st.routes["GET /v1/unapplied-receipts"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, st)
	status(t, "receipts unread", b.get(ui.ArDocPath(ui.ArDownPayments, arDocIDs.downPayment.String())), http.StatusOK)
	status(t, "no id", b.get(ui.ArDocPath(ui.ArRefunds, "x")), http.StatusNotFound)
	st.routes["GET /v1/bad-debt-reliefs/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "gone", b.get(ui.ArDocPath(ui.ArReliefs, arDocIDs.relief.String())), http.StatusNotFound)
	st2 := arDocsStub(t, "received", arDocPerms...)
	st2.routes["GET /v1/customer-invoices"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b2, _ := stubStack(t, st2)
	status(t, "invoices unread", b2.get(ui.ArDocPath(ui.ArDownPayments, arDocIDs.downPayment.String())), http.StatusOK)
	_, rb, _ := stubStack(t, arDocsStub(t, "requested", permReadReceivables))
	if body := rb.get(ui.ArDocPath(ui.ArDownPayments, arDocIDs.downPayment.String())).body; strings.Contains(body, "/receive") ||
		strings.Contains(body, `href="/customers/`) || strings.Contains(body, `href="/journal-entries/`) {
		t.Error("a person who may only read: got a decision offered, or the customer or an entry linked")
	}
}

// TestArDocActionsStubbed: each decision sent at the page's version with
// what was typed, done to the page saying so; what is wrong stays on the
// page at its field; the API's refusal; a form that is not the page's.
func TestArDocActionsStubbed(t *testing.T) {
	st := arDocsStub(t, "requested", arDocPerms...)
	var sent string
	ok := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
		sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + string(body)
		if strings.HasPrefix(r.URL.Path, "/v1/customer-refunds/") {
			taggedOf(t, `"3"`, arRefundOf("cancelled"))(w, r)
			return
		}
		taggedOf(t, `"3"`, arDownPaymentOf("received"))(w, r)
	}
	st.routes["POST /v1/customer-down-payments/"], st.routes["POST /v1/customer-refunds/"] = ok, ok
	_, b, token := stubStack(t, st)
	dp, refund := ui.ArDocPath(ui.ArDownPayments, arDocIDs.downPayment.String()), ui.ArDocPath(ui.ArRefunds, arDocIDs.refund.String())
	for name, c := range map[string]struct {
		path   string
		fields url.Values
		want   int
		says   string
		sent   []string
	}{
		"receive": {dp + "/receive", url.Values{"receipt": {arDocIDs.receipt.String()}, ui.FieldPostingDate: {"2026-06-10"}}, http.StatusSeeOther, "",
			[]string{":receive", `"2"`, `"receipt_journal_entry_id":"` + arDocIDs.receipt.String(), `"posting_date":"2026-06-10"`}},
		"receive no receipt": {dp + "/receive", url.Values{ui.FieldPostingDate: {"10.06.2026"}}, 422, "Choose the receipt.", nil},
		"clear": {dp + "/clear", url.Values{"invoice": {arDocIDs.invoice.String()}, "amount": {"300.00"}, ui.FieldCurrency: {"EUR"}}, http.StatusSeeOther, "",
			[]string{":clear", `"amount":{"amount":"300.00","currency":"EUR"}`}},
		"clear all":        {dp + "/clear", url.Values{"invoice": {arDocIDs.invoice.String()}}, http.StatusSeeOther, "", []string{":clear"}},
		"clear wrong":      {dp + "/clear", url.Values{"amount": {"lots"}}, 422, "Choose the invoice.", nil},
		"reverse clearing": {dp + "/reverse-clearing", url.Values{}, http.StatusSeeOther, "", []string{":reverseClearing"}},
		"reverse":          {dp + "/reverse", url.Values{"reason": {"Paid twice"}}, http.StatusSeeOther, "", []string{":reverse", `"reason":"Paid twice"`}},
		"cancel":           {dp + "/cancel", url.Values{"reason": {"Not needed"}}, http.StatusSeeOther, "", []string{":cancel"}},
		"cancel no reason": {dp + "/cancel", url.Values{"reason": {" "}}, 422, "Enter the reason.", nil},
		"refund cancel": {refund + "/cancel", url.Values{"reason": {"Paid by cheque"}}, http.StatusSeeOther, "",
			[]string{"/v1/customer-refunds/" + arDocIDs.refund.String() + ":cancel"}},
	} {
		t.Run(name, func(t *testing.T) {
			sent = ""
			shown := "requested"
			if strings.Contains(c.path, "/clear") {
				shown = "received"
			}
			st.routes["GET /v1/customer-down-payments/"] = taggedOf(t, `"2"`, arDownPaymentOf(shown))
			r := arPost(b, token, c.path, c.fields)
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says)
			}
			holds(t, name+" sent", sent, c.sent...)
		})
	}
	st.routes["POST /v1/customer-down-payments/"] = answer(409, problemJSON(409, "ledger.period_not_open"))
	status(t, "refused", arPost(b, token, dp+"/cancel", url.Values{"reason": {"x"}}), http.StatusConflict)
	status(t, "no id", arPost(b, token, ui.ArDocPath(ui.ArDownPayments, "x")+"/cancel", url.Values{}), http.StatusNotFound)
	status(t, "not the page's form", arPost(b, token, dp+"/cancel", url.Values{"if_match": {""}}), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", arPost(b, token, dp+"/cancel", url.Values{"reason": {"x"}}), http.StatusServiceUnavailable)
}

// TestArRequestFormsStubbed: a down payment requested in the company's
// currency; a refund of the customer's credit items; a credit memo
// request's refund by its number, at the request's version; what is
// wrong said at its field; the API's refusal.
func TestArRequestFormsStubbed(t *testing.T) {
	st := arDocsStub(t, "requested", arDocPerms...)
	sent := &bodies{}
	st.routes["POST /v1/customer-down-payments"] = sent.answering(answer(http.StatusCreated, mustJSON(t, arDownPaymentOf("requested"))))
	st.routes["POST /v1/customer-refunds"] = sent.answering(answer(http.StatusCreated, mustJSON(t, arRefundOf("requested"))))
	var ifMatch string
	st.routes["POST /v1/credit-memo-requests/"] = func(w http.ResponseWriter, r *http.Request) {
		ifMatch = r.URL.Path + " " + r.Header.Get("If-Match")
		answer(http.StatusCreated, mustJSON(t, arRefundOf("requested")))(w, r)
	}
	_, b, token := stubStack(t, st)
	company := collectionCompany.String()
	if !strings.Contains(b.get(ui.CollNewPath(ui.CollDownPayments, url.Values{ui.FieldCompany: {company}})).body, `value="EUR"`) {
		t.Error("the down payment's form: not in the company's currency")
	}
	item := "2026:" + collRecIDs.entry.String() + ":1"
	for name, c := range map[string]struct {
		kind   string
		fields url.Values
		want   int
		says   string
		body   string
	}{
		"down payment": {ui.CollDownPayments, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollAmount: {"500.00"},
			ui.FieldCurrency: {"EUR"}, ui.FieldCollDueDate: {"2026-07-15"}, ui.FieldCollTaxCode: {"Z0"}, ui.FieldCollReference: {"PO-1"}}, http.StatusSeeOther,
			"", `"amount":{"amount":"500.00","currency":"EUR"}`},
		"down payment empty": {ui.CollDownPayments, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}}, 422, "Enter the amount.", ""},
		"down payment wrong": {ui.CollDownPayments, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollAmount: {"lots"},
			ui.FieldCollDueDate: {"soon"}, ui.FieldCollReference: {strings.Repeat("x", 41)}}, 422, "Enter the currency.", ""},
		"refund": {ui.CollRefunds, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldClearingItem: {item}, ui.FieldCollPaymentMethod: {"T"}}, http.StatusSeeOther, "", `"line_no":1`},
		"refund none": {ui.CollRefunds, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()}}, 422,
			"Choose at least one of the customer's credit items.", ""},
		"request":      {ui.CollRequestRefund, url.Values{ui.FieldCompany: {company}, ui.FieldCollRequest: {"CMR-1"}}, http.StatusSeeOther, "", ""},
		"request none": {ui.CollRequestRefund, url.Values{ui.FieldCompany: {company}}, 422, "Enter the request's number.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := collForm(b, token, c.kind, c.fields)
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says)
			}
			if c.body != "" && !strings.Contains(sent.last(), c.body) {
				t.Errorf("%s: sent %s, want %s in it", name, sent.last(), c.body)
			}
		})
	}
	holds(t, "the request's refund", ifMatch, "/v1/credit-memo-requests/"+arDocIDs.request.String()+":refund", `"4"`)
	st.routes["GET /v1/credit-memo-requests"] = answer(200, `{"items":[]}`)
	unknown := collForm(b, token, ui.CollRequestRefund, url.Values{ui.FieldCompany: {company}, ui.FieldCollRequest: {"CMR-9"}})
	status(t, "request unknown", unknown, http.StatusUnprocessableEntity)
	holds(t, "request unknown", unknown.page(t).mainText(), "No credit memo request of the company has this number.")
	st.routes["GET /v1/credit-memo-requests"] = answer(403, problemJSON(403, "auth.permission_denied"))
	status(t, "requests refused", collForm(b, token, ui.CollRequestRefund, url.Values{ui.FieldCompany: {company}, ui.FieldCollRequest: {"CMR-1"}}),
		http.StatusForbidden)
	st.routes["POST /v1/customer-down-payments"] = answer(422, `{"type":"about:blank","title":"No","status":422,"code":"request.invalid",`+
		`"errors":[{"field":"due_date","code":"invalid","message":"too late"}]}`)
	refused := collForm(b, token, ui.CollDownPayments, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollAmount: {"5"},
		ui.FieldCurrency: {"EUR"}, ui.FieldCollDueDate: {"2027-07-15"}})
	status(t, "refused", refused, http.StatusUnprocessableEntity)
}
