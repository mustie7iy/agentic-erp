package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// stubAudit are the audit fields of a document at a version.
func stubAudit(id uuid.UUID, version int) string {
	return fmt.Sprintf(`"id":%q,"version":%d,"created_at":"2026-12-01T10:00:00Z","created_by":%q,"updated_at":"2026-12-01T10:00:00Z"`, id, version,
		uuid.NewString())
}

// dpRequestJSON is a down payment request of the company and supplier in
// the status, with its extra fields (a leading comma each).
func dpRequestJSON(id, company, supplier uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{%s,"document_number":"DP100001","legal_entity_id":%q,"supplier_id":%q,"amount":%s,"tax_amount":%s,"due_date":"2026-12-15",
		"status":%q%s}`, stubAudit(id, 2), company, supplier, cad("113.00"), cad("13.00"), status, extra)
}

// payablesStub is the API of one company with a supplier, an open down
// payment request for an order, and a cancelled one.
type payablesStub struct {
	st                       *stubbed
	company, supplier, order uuid.UUID
	open, cancelled, report  uuid.UUID
	openPath, cancelledPath  string
	companies, partners      string
}

func newPayablesStub(permissions ...string) *payablesStub {
	u := uuid.New
	c := &payablesStub{company: u(), supplier: u(), order: u(), open: u(), cancelled: u(), report: u()}
	c.openPath, c.cancelledPath = ui.DPRequestPath(c.open.String()), ui.DPRequestPath(c.cancelled.String())
	c.companies = `{"items":[` + companyJSON(c.company, "3000", "Maple", "CA", "CAD") + `]}`
	c.partners = `{"items":[` + partnerJSON(c.supplier, "BP100001", "Acme Supplies") + `]}`
	open := dpRequestJSON(c.open, c.company, c.supplier, "open", fmt.Sprintf(`,"purchase_order_id":%q,"tax_code":"P1","reference":"ACME-DP-7"`, c.order))
	cancelled := dpRequestJSON(c.cancelled, c.company, c.supplier, "cancelled", `,"cancel_reason":"Asked twice"`)
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                       answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities":                           answer(200, c.companies),
		"GET /v1/legal-entities/":                          answer(200, `{"legal_entity_id":"`+c.company.String()+`","date":"2026-12-01","time_zone":"America/Toronto"}`),
		"GET /v1/business-partners":                        answer(200, c.partners),
		"GET /v1/down-payment-requests":                    answer(200, `{"items":[`+open+`,`+cancelled+`],"next_page_token":"p2"}`),
		"GET /v1/down-payment-requests/":                   func(w http.ResponseWriter, r *http.Request) { answer(200, cancelled)(w, r) },
		"GET /v1/purchase-orders/":                         answer(200, poJSON(c.order, c.company, c.supplier, "released", "")),
		"GET /v1/purchase-orders":                          answer(200, `{"items":[`+poJSON(c.order, c.company, c.supplier, "released", "")+`]}`),
		"GET /v1/expense-reports":                          answer(200, `{"items":[`+expenseJSON(c.report, c.company, "entered")+`]}`),
		"GET /v1/expense-reports/":                         answer(200, expenseJSON(c.report, c.company, "entered")),
		"GET /v1/cost-centers":                             answer(200, `{"items":[`+centerJSON(u(), c.company, "SALES")+`]}`),
		"GET /v1/accounts":                                 answer(200, `{"items":[`+masterAccountJSON(u(), "6420", "expense", "active", c.company)+`]}`),
		"GET /v1/intercompany-billings":                    answer(200, `{"items":[`+icBillingJSON(u(), c.company)+`],"next_page_token":"b2"}`),
		"GET /v1/supplier-invoices/":                       answer(200, invoiceJSON(u())),
		"GET /v1/principal-names":                          answer(200, `{"items":[]}`),
		"GET /v1/match-results":                            answer(200, `{"items":[]}`),
		"GET /v1/recommendations":                          answer(200, `{"items":[]}`),
		"GET /v1/down-payment-requests/" + c.open.String(): answer(200, open),
	}}
	return c
}

// expenseJSON is an expense report of the company in the status, with a
// line of a type the configuration still names and one it no longer
// does; a posted one names its entry and due date, a submitted one is its
// employee's and names its approval request, an approved one is its
// employee's, approved at once without a request.
func expenseJSON(id, company uuid.UUID, status string) string {
	posted := `,"submitted_by_employee":false`
	switch status {
	case "posted":
		posted += fmt.Sprintf(`,"posting_date":"2026-12-02","journal_entry_id":%q,"journal_entry_year":2026,"payment_term_code":"NT30","net_due_date":"2027-01-01"`,
			uuid.NewString())
	case "submitted":
		posted = fmt.Sprintf(`,"submitted_by_employee":true,"workflow_request_id":%q`, expenseRequest)
	case "approved":
		posted = `,"submitted_by_employee":true`
	}
	return fmt.Sprintf(`{%s,"document_number":"ER100001","legal_entity_id":%q,"company_code":"3000","company_name":"Maple","employee_id":%q,
		"employee_number":"BP100061","employee_name":"Sam Sales","report_date":"2026-12-01","description":"Montreal visit","gross_amount":%s,
		"tax_amount":%s,"net_amount":%s,"status":%q%s,"lines":[
		{"line_no":1,"expense_date":"2026-11-24","supply_country":"CA","supply_date":"2026-11-24","warnings":[],"expense_type":"LODGING","expense_type_name":"Lodging","account_id":%q,"account_number":"6410",
		"account_name":"Travel","amount":%s,"tax_code":"P1","tax_amount":%s,"net_amount":%s,"cost_center_id":%q,"cost_center_code":"SALES","cost_center_name":"Sales"},
		{"line_no":2,"expense_date":"2026-11-24","supply_country":"CA","supply_date":"2026-11-24","warnings":[],"expense_type":"OLD","account_id":%q,"account_number":"6420","account_name":"Meals","amount":%s,
		"tax_amount":%s,"net_amount":%s,"description":"Dinner"}]}`,
		stubAudit(id, 1), company, uuid.NewString(), cad("282.50"), cad("26.00"), cad("256.50"), status, posted, uuid.NewString(), cad("226.00"), cad("26.00"),
		cad("200.00"), uuid.NewString(), uuid.NewString(), cad("56.50"), cad("0.00"), cad("56.50"))
}

// icBillingJSON is a billing to the company.
func icBillingJSON(id, receiving uuid.UUID) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"document_number":"BD000001","legal_entity_id":%q,"company_code":"AE01","customer_id":%q,"customer_number":"BP100077",
		"customer_name":"Maple","receiving_legal_entity_id":%q,"receiving_company_code":"3000","purchase_order_id":%q,"purchase_order_number":"PO000042",
		"issue_document_id":%q,"issue_document_number":"MD7","billing_date":"2026-11-22","posting_date":"2026-11-22","currency":"CAD","net_amount":%s,
		"tax_amount":%s,"gross_amount":%s,"customer_invoice_id":%q,"customer_invoice_number":"CI3","journal_entry_id":%q,"journal_entry_year":2026,
		"journal_entry_number":"1400000003","items":[],"created_at":"2026-11-22T10:00:00Z","created_by":%q}`,
		id, u(), u(), receiving, u(), u(), cad("320.00"), cad("0.00"), cad("320.00"), u(), u(), u())
}

// expenseRequest is the approval request a submitted report names.
var expenseRequest = uuid.New()

// TestExpenseApprovalStubbed (ADR-0074 As built V111a/b): a report its
// employee submitted waits for its approval: its page says so, names
// whose it is and links its request to a person who may read requests,
// and offers no posting; approved, it is posted as an entered one; the
// list's tabs name every status; without the requests' read the request
// is named, not linked.
func TestExpenseApprovalStubbed(t *testing.T) {
	c := newPayablesStub(append(payablesEverything, permReadApprovals)...)
	c.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(c.report, c.company, "submitted"))
	_, b, _ := stubStack(t, c.st)
	path := ui.ExpensePath(c.report.String())
	post := `action="` + path + "/" + ui.ExpensePost + `"`
	doc := b.get(path)
	holds(t, "submitted", doc.page(t).mainText(), "Submitted", "Waiting for approval", "Submitted by the employee", "Approval request", expenseRequest.String())
	if strings.Contains(doc.body, post) {
		t.Error("submitted: got the posting offered, want none until it is approved")
	}
	if !strings.Contains(doc.body, `href="`+ui.ApprovalsPath+"/"+expenseRequest.String()+`"`) {
		t.Error("submitted: got no link to its approval request")
	}
	c.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(c.report, c.company, "approved"))
	doc = b.get(path)
	holds(t, "approved", doc.page(t).mainText(), "Approved", "Submitted by the employee", "Post the report")
	if !strings.Contains(doc.body, post) || strings.Contains(doc.body, "Waiting for approval") {
		t.Error("approved: got no posting, or still waiting, want the posting offered")
	}
	holds(t, "the tabs", b.get(ui.ExpensesPath).page(t).mainText(), "Entered", "Submitted", "Approved", "Posted", "Rejected", "Withdrawn")
	c.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(c.report, c.company, "entered"))
	holds(t, "entered", b.get(path).page(t).mainText(), "Entered by an accountant")

	reader := newPayablesStub(payablesEverything...)
	reader.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(reader.report, reader.company, "submitted"))
	_, rb, _ := stubStack(t, reader.st)
	unlinked := rb.get(ui.ExpensePath(reader.report.String()))
	holds(t, "without the requests' read", unlinked.page(t).mainText(), expenseRequest.String())
	if strings.Contains(unlinked.body, `href="`+ui.ApprovalsPath+"/") {
		t.Error("without the requests' read: got the request linked")
	}
}

// payablesEverything are the permissions of a person who may do all the
// lane's payables screens do.
var payablesEverything = []string{permReadInvoices, permRequestDownPayments, permReadCompanies, permReadSuppliers, permReadOrders, permReadExpenses,
	permWriteExpenses, permPostExpenses, permReadEntries, permCaptureInvoices, permReadBillings}

// TestDPRequestsStubbed: the requests' list names each supplier, offers
// a new request, and pages on; a request's page shows its facts and,
// while open, its cancellation, which a missing reason stops before the
// API; cancelled, the page says so; refused, the page says why; the
// form requests one from what was typed, its supplier and order looked
// up, and says what is wrong; a person without the permission is told.
func TestDPRequestsStubbed(t *testing.T) {
	c := newPayablesStub(payablesEverything...)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.DPRequestsPath + "?status=open")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "DP100001", "Acme Supplies", "113.00", "Request a down payment")
	if !strings.Contains(l.body, "page=p2") {
		t.Error("the list: got no next page")
	}
	status(t, "a filter not valid", b.get(ui.DPRequestsPath+"?legal_entity_id=x"), http.StatusBadRequest)
	doc := b.get(c.openPath)
	status(t, "the open request", doc, http.StatusOK)
	holds(t, "the open request", doc.page(t).mainText(), "4500000001", "ACME-DP-7", "Cancel the request")
	action := c.openPath + "/" + ui.DPRequestCancel
	v := formValues(doc.page(t).form(action))
	var got sentCall
	route := "POST /v1/down-payment-requests/" + c.open.String() + ":cancel"
	c.st.routes[route] = receive(&got, 200, dpRequestJSON(c.open, c.company, c.supplier, "cancelled", ""))
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)},
			ui.FieldComment: {reason}}
	}
	r := b.do(http.MethodPost, action, form(" "))
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if got.body != "" {
		t.Error("no reason: got a cancellation sent")
	}
	r = b.do(http.MethodPost, action, form("Order changed"))
	if r.status != http.StatusSeeOther || r.location() != c.openPath+"?done=cancelled" {
		t.Fatalf("the cancellation: got %d to %q", r.status, r.location())
	}
	if got.ifMatch != `"2"` || got.body != `{"reason":"Order changed"}` {
		t.Errorf("the cancellation: got %s at %q, want the reason at the request's version", got.body, got.ifMatch)
	}
	c.st.routes[route] = answer(409, problemJSON(409, "payables.request_in_payment_run"))
	r = b.do(http.MethodPost, action, form("Order changed"))
	status(t, "in a run", r, http.StatusConflict)
	holds(t, "in a run", r.page(t).mainText(), "A payment run is paying this request")
	holds(t, "cancelled", b.get(c.cancelledPath+"?done=cancelled").page(t).mainText(), "Asked twice", "The down payment request is cancelled.")
	status(t, "an address naming none", b.get(ui.DPRequestsPath+"/x"), http.StatusNotFound)
	status(t, "a cancellation naming none", b.do(http.MethodPost, ui.DPRequestsPath+"/x/cancel", form("x")), http.StatusNotFound)
	newDPRequestCases(t, c, b, token)
}

// newDPRequestCases are the form's cases.
func newDPRequestCases(t *testing.T, c *payablesStub, b *browser, token string) {
	t.Helper()
	f := b.get(ui.NewDPRequestPath)
	status(t, "the form", f, http.StatusOK)
	v := formValues(f.page(t).form(ui.NewDPRequestPath))
	if v.Get(ui.FieldCompany) != c.company.String() || v.Get(ui.FieldDPDue) != "2026-12-01" || v.Get(ui.FieldDPCurrency) != "CAD" {
		t.Errorf("the form: got %v, want the only company, its today and currency", v)
	}
	var got sentCall
	c.st.routes["POST /v1/down-payment-requests"] = receive(&got, 201, dpRequestJSON(c.open, c.company, c.supplier, "open", ""))
	form := func(change url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldDPSupplier: {"BP100001"}, ui.FieldDPOrder: {"4500000001"}, ui.FieldDPAmount: {"113.00"}, ui.FieldDPCurrency: {"cad"},
			ui.FieldDPTaxCode: {"P1"}, ui.FieldDPDue: {"2026-12-15"}, ui.FieldDPReference: {"ACME-DP-7"}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	r := b.do(http.MethodPost, ui.NewDPRequestPath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != c.openPath+"?done=created" {
		t.Fatalf("the request: got %d to %q", r.status, r.location())
	}
	for _, want := range []string{`"supplier_id":"` + c.supplier.String(), `"purchase_order_id":"` + c.order.String(), `"currency":"CAD"`, `"amount":"113.00"`,
		`"tax_code":"P1"`, `"reference":"ACME-DP-7"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the request: got %s, want %s", got.body, want)
		}
	}
	got = sentCall{}
	r = b.do(http.MethodPost, ui.NewDPRequestPath, form(url.Values{ui.FieldCompany: {""}, ui.FieldDPSupplier: {""}, ui.FieldDPAmount: {"lots"},
		ui.FieldDPCurrency: {"dollars"}, ui.FieldDPDue: {""}, ui.FieldDPReference: {strings.Repeat("r", 101)}}))
	status(t, "a wrong form", r, http.StatusUnprocessableEntity)
	holds(t, "a wrong form", r.page(t).mainText(), "Choose the company.", "Enter the supplier.", "Enter the amount as digits", "three-letter ISO code",
		"Enter the date.", "This is too long.")
	if got.body != "" {
		t.Error("a wrong form: got it sent")
	}
	holds(t, "a wrong date", b.do(http.MethodPost, ui.NewDPRequestPath, form(url.Values{ui.FieldDPDue: {"soon"}})).page(t).mainText(), "year-month-day")
	c.st.routes["GET /v1/purchase-orders"] = answer(200, `{"items":[]}`)
	holds(t, "an order none has", b.do(http.MethodPost, ui.NewDPRequestPath, form(nil)).page(t).mainText(), "No purchase order of the company")
	c.st.routes["GET /v1/purchase-orders"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "orders unread", b.do(http.MethodPost, ui.NewDPRequestPath, form(nil)), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	r = b.do(http.MethodPost, ui.NewDPRequestPath, form(url.Values{ui.FieldDPOrder: {c.order.String()}, ui.FieldDPSupplier: {"Nobody"}}))
	status(t, "a supplier none is", r, http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, c.partners)
	c.st.routes["POST /v1/down-payment-requests"] = answer(422, problemJSON(422, "payables.supplier_not_usable"))
	r = b.do(http.MethodPost, ui.NewDPRequestPath, form(url.Values{ui.FieldDPOrder: {""}, ui.FieldDPTaxCode: {""}, ui.FieldDPReference: {""}}))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The down payment request was not created")
}

// TestDPRequestsBarred: without the permission to request, the list
// offers no new request, the request no cancellation, and the form and
// its send say the permission is missing; orders and suppliers the
// person may not read are shown by their ids; the API's refusals of the
// list and of a request are said.
func TestDPRequestsBarred(t *testing.T) {
	c := newPayablesStub(permReadInvoices)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.DPRequestsPath)
	if strings.Contains(l.body, `href="`+ui.NewDPRequestPath+`"`) {
		t.Error("the list: got a new request offered")
	}
	doc := b.get(c.openPath)
	holds(t, "the request", doc.page(t).mainText(), c.order.String(), c.supplier.String())
	if strings.Contains(doc.body, "Cancel the request") {
		t.Error("the request: got its cancellation offered")
	}
	status(t, "the form", b.get(ui.NewDPRequestPath), http.StatusForbidden)
	r := b.do(http.MethodPost, ui.NewDPRequestPath, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}})
	status(t, "a send", r, http.StatusForbidden)
	holds(t, "a send", r.page(t).mainText(), "You may not request down payments")
	c.st.routes["GET /v1/down-payment-requests"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.DPRequestsPath), http.StatusForbidden)
	c.st.routes["GET /v1/down-payment-requests/"+c.open.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a request gone", b.get(c.openPath), http.StatusNotFound)
	c.st.routes["GET /v1/down-payment-requests/"+c.open.String()] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "a request refused", b.get(c.openPath), http.StatusForbidden)
	c.st.routes["GET /v1/down-payment-requests"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.DPRequestsPath), http.StatusServiceUnavailable)
}

// TestDPRequestOrderUnnamed: an order the person may read but the API
// cannot name is shown by its id, without a link.
func TestDPRequestOrderUnnamed(t *testing.T) {
	c := newPayablesStub(permReadInvoices, permReadOrders)
	c.st.routes["GET /v1/purchase-orders/"] = answer(500, problemJSON(500, "platform.internal"))
	_, b, _ := stubStack(t, c.st)
	doc := b.get(c.openPath)
	holds(t, "the request", doc.page(t).mainText(), c.order.String())
	if strings.Contains(doc.body, `href="/purchase-orders/`) {
		t.Error("the request: got a link to an order not named")
	}
}

// TestExpensesStubbed: the reports' list names each employee and offers
// a new report; a report's page shows its lines and the API's totals and,
// while entered, its posting on an optional date, which a date that is
// none stops; posted, the page names the entry; the form enters a report
// from its lines, a line added draws it again, a line ticked or empty is
// left out, its cost center looked up; what is wrong is said by field
// and line, and the API's words on a line under it.
func TestExpensesStubbed(t *testing.T) {
	c := newPayablesStub(payablesEverything...)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.ExpensesPath + "?status=entered")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "ER100001", "Sam Sales", "282.50", "Enter an expense report")
	status(t, "a filter not valid", b.get(ui.ExpensesPath+"?legal_entity_id=x"), http.StatusBadRequest)
	path := ui.ExpensePath(c.report.String())
	doc := b.get(path)
	holds(t, "the report", doc.page(t).mainText(), "LODGING Lodging", "SALES Sales", "Dinner", "256.50", "Post the report")
	action := path + "/" + ui.ExpensePost
	v := formValues(doc.page(t).form(action))
	var got sentCall
	route := "POST /v1/expense-reports/" + c.report.String() + ":post"
	c.st.routes[route] = receive(&got, 200, expenseJSON(c.report, c.company, "posted"))
	form := func(day string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)},
			ui.FieldPostingDate: {day}}
	}
	status(t, "a date that is none", b.do(http.MethodPost, action, form("soon")), http.StatusUnprocessableEntity)
	r := b.do(http.MethodPost, action, form("2026-12-02"))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=posted" || got.body != `{"posting_date":"2026-12-02"}` || got.ifMatch != `"1"` {
		t.Fatalf("the posting: got %d to %q with %s at %q", r.status, r.location(), got.body, got.ifMatch)
	}
	c.st.routes[route] = answer(422, problemJSON(422, "ledger.period_not_open"))
	status(t, "refused", b.do(http.MethodPost, action, form("")), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(c.report, c.company, "posted"))
	holds(t, "posted", b.get(path+"?done=posted").page(t).mainText(), "NT30", "2027-01-01", "The expense report is posted")
	status(t, "an address naming none", b.get(ui.ExpensesPath+"/x"), http.StatusNotFound)
	status(t, "a posting naming none", b.do(http.MethodPost, ui.ExpensesPath+"/x/post", form("")), http.StatusNotFound)
	newExpenseCases(t, c, b, token)
}

// newExpenseCases are the form's cases.
func newExpenseCases(t *testing.T, c *payablesStub, b *browser, token string) {
	t.Helper()
	f := b.get(ui.NewExpensePath)
	status(t, "the form", f, http.StatusOK)
	v := formValues(f.page(t).form(ui.NewExpensePath))
	if v.Get(ui.FieldCompany) != c.company.String() || v.Get(ui.FieldExpCurrency) != "CAD" {
		t.Errorf("the form: got %v, want the only company and its currency", v)
	}
	form := func(change url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldExpEmployee: {"BP100001"}, ui.FieldExpCurrency: {"CAD"}, ui.FieldExpText: {"Montreal visit"},
			ui.FieldExpLineDate: {"2026-11-24", "2026-11-24", ""}, ui.FieldExpLineType: {"LODGING", "MEALS", ""},
			ui.FieldExpLineAmount: {"226.00", "56.50", ""}, ui.FieldExpLineTax: {"P1", "", ""}, ui.FieldExpLineCenter: {"SALES", "", ""},
			ui.FieldExpLineText: {"", "Dinner", ""}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	add := b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldOp: {ui.OpAdd}}))
	status(t, "a line added", add, http.StatusOK)
	if n := strings.Count(add.body, `name="`+ui.FieldExpLineDate+`"`); n != 3 {
		t.Errorf("a line added: got %d lines, want 3", n)
	}
	var got sentCall
	c.st.routes["POST /v1/expense-reports"] = receive(&got, 201, expenseJSON(c.report, c.company, "entered"))
	r := b.do(http.MethodPost, ui.NewExpensePath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != ui.ExpensePath(c.report.String())+"?done=created" {
		t.Fatalf("the report: got %d to %q", r.status, r.location())
	}
	for _, want := range []string{`"employee_id":"` + c.supplier.String(), `"description":"Montreal visit"`, `"expense_type":"LODGING"`, `"cost_center_id"`,
		`"description":"Dinner"`, `"amount":"56.50","currency":"CAD"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the report: got %s, want %s", got.body, want)
		}
	}
	if strings.Count(got.body, `"expense_date"`) != 2 {
		t.Errorf("the report: got %s, want the empty line left out", got.body)
	}
	got = sentCall{}
	r = b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldCompany: {""}, ui.FieldExpEmployee: {""}, ui.FieldExpCurrency: {"x"},
		ui.FieldExpText: {strings.Repeat("t", 201)}, ui.FieldExpLineDate: {"soon"}, ui.FieldExpLineType: {""}, ui.FieldExpLineAmount: {"lots"},
		ui.FieldExpLineTax: {""}, ui.FieldExpLineCenter: {"SALES"}, ui.FieldExpLineText: {strings.Repeat("d", 201)}}))
	status(t, "a wrong form", r, http.StatusUnprocessableEntity)
	holds(t, "a wrong form", r.page(t).mainText(), "Choose the company.", "Enter the employee.", "three-letter ISO code", "This is too long.",
		"year-month-day", "Enter the expense type's code.", "Enter the amount as digits")
	if got.body != "" {
		t.Error("a wrong form: got it sent")
	}
	r = b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldExpLineRemove: {"1", "2"}}))
	holds(t, "every line left out", r.page(t).mainText(), "Enter at least one expense.")
	c.st.routes["GET /v1/cost-centers"] = answer(200, `{"items":[]}`)
	holds(t, "a cost center none has", b.do(http.MethodPost, ui.NewExpensePath, form(nil)).page(t).mainText(), "No cost center of the company has this code.")
	c.st.routes["GET /v1/cost-centers"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "cost centers unread", b.do(http.MethodPost, ui.NewExpensePath, form(nil)), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	status(t, "an employee none is", b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldExpEmployee: {"Nobody"},
		ui.FieldExpLineCenter: {"", "", ""}})), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, c.partners)
	c.st.routes["POST /v1/expense-reports"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"payables.unknown_expense_type",`+
		`"errors":[{"field":"lines[1].expense_type","code":"invalid","message":"MEALS is no expense type of the company."},{"field":"lines[9].x","code":"invalid","message":"far"},`+
		`{"field":"lines[x].y","code":"invalid","message":"odd"},{"field":"employee_id","code":"invalid","message":"other"}]}`)
	r = b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldExpLineCenter: {"", "", ""}}))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The expense report was not entered", "MEALS is no expense type of the company.")
}

// TestExpensesBarred: without the permissions to enter and post, the
// list offers no new report, the report no posting, the form and its
// send say what is missing; an employee and an entry the person may not
// read are not linked; the API's refusals are said.
func TestExpensesBarred(t *testing.T) {
	c := newPayablesStub(permReadExpenses)
	c.st.routes["GET /v1/expense-reports/"] = answer(200, expenseJSON(c.report, c.company, "posted"))
	_, b, token := stubStack(t, c.st)
	if strings.Contains(b.get(ui.ExpensesPath).body, `href="`+ui.NewExpensePath+`"`) {
		t.Error("the list: got a new report offered")
	}
	doc := b.get(ui.ExpensePath(c.report.String()))
	if strings.Contains(doc.body, `href="/journal/entries/`) || strings.Contains(doc.body, `href="/suppliers/`) {
		t.Error("the report: got links the person may not follow")
	}
	status(t, "the form", b.get(ui.NewExpensePath), http.StatusForbidden)
	status(t, "a send", b.do(http.MethodPost, ui.NewExpensePath, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusForbidden)
	c.st.routes["GET /v1/expense-reports"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.ExpensesPath), http.StatusForbidden)
	c.st.routes["GET /v1/expense-reports/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a report gone", b.get(ui.ExpensePath(c.report.String())), http.StatusNotFound)
	c.st.routes["GET /v1/expense-reports"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.ExpensesPath), http.StatusServiceUnavailable)
}

// TestNewInvoiceStubbed: the form enters a parked invoice from its header
// and first item, its supplier, account and cost center looked up; what
// is wrong is said by field and nothing is sent; refused, the form says
// why with what was typed; the queue links the form, the billings to
// enter and the down payment requests; without the permission the form
// says so.
func TestNewInvoiceStubbed(t *testing.T) {
	c := newPayablesStub(payablesEverything...)
	c.st.routes["GET /v1/supplier-invoices"] = answer(200, `{"items":[]}`)
	_, b, token := stubStack(t, c.st)
	q := b.get(ui.InvoicesPath)
	for _, href := range []string{ui.NewInvoicePath, ui.ICBillingsPath, ui.DPRequestsPath} {
		if !strings.Contains(q.body, `href="`+href+`"`) {
			t.Errorf("the queue: got no link to %s", href)
		}
	}
	f := b.get(ui.NewInvoicePath)
	status(t, "the form", f, http.StatusOK)
	v := formValues(f.page(t).form(ui.NewInvoicePath))
	if v.Get(ui.FieldNewInvDate) != "2026-12-01" || v.Get(ui.FieldNewInvCurrency) != "CAD" || v.Get(ui.FieldNewInvKind) != "invoice" {
		t.Errorf("the form: got %v, want the company's today, currency and an invoice", v)
	}
	invoice := uuid.New()
	var got sentCall
	c.st.routes["POST /v1/supplier-invoices"] = receive(&got, 201, invoiceJSON(invoice))
	form := func(change url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldNewInvKind: {"invoice"}, ui.FieldNewInvSupplier: {"BP100001"}, ui.FieldNewInvReference: {"INV-9"}, ui.FieldNewInvDate: {"2026-12-01"},
			ui.FieldNewInvCurrency: {"cad"}, ui.FieldNewInvGross: {"113.00"}, ui.FieldNewInvTax: {"13.00"}, ui.FieldNewInvText: {"Paper"},
			ui.FieldNewInvQuantity: {"10"}, ui.FieldNewInvUnit: {"ea"}, ui.FieldNewInvAmount: {"100.00"}, ui.FieldNewInvTaxCode: {"p1"},
			ui.FieldNewInvAccount: {"6420"}, ui.FieldNewInvCenter: {"SALES"}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	r := b.do(http.MethodPost, ui.NewInvoicePath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != invoicePath(invoice)+"?done=entered" {
		t.Fatalf("the invoice: got %d to %q", r.status, r.location())
	}
	for _, want := range []string{`"supplier_reference":"INV-9"`, `"unit":"EA"`, `"tax_code":"P1"`, `"account_id"`, `"cost_center_id"`, `"source":"manual"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the invoice: got %s, want %s", got.body, want)
		}
	}
	got = sentCall{}
	r = b.do(http.MethodPost, ui.NewInvoicePath, form(url.Values{ui.FieldCompany: {""}, ui.FieldNewInvSupplier: {""}, ui.FieldNewInvReference: {""},
		ui.FieldNewInvDate: {""}, ui.FieldNewInvCurrency: {""}, ui.FieldNewInvGross: {"x"}, ui.FieldNewInvQuantity: {"x"}, ui.FieldNewInvUnit: {""},
		ui.FieldNewInvText: {strings.Repeat("t", 201)}, ui.FieldNewInvAccount: {""}}))
	status(t, "a wrong form", r, http.StatusUnprocessableEntity)
	holds(t, "a wrong form", r.page(t).mainText(), "Choose the company.", "Enter the supplier.", "Enter the supplier's invoice number.",
		"Enter the quantity as a number", "Enter the unit's code.", "Enter the account's number.", "This is too long.")
	if got.body != "" {
		t.Error("a wrong form: got it sent")
	}
	holds(t, "a reference too long", b.do(http.MethodPost, ui.NewInvoicePath, form(url.Values{ui.FieldNewInvReference: {strings.Repeat("r", 41)},
		ui.FieldNewInvSupplier: {"Nobody"}})).page(t).mainText(), "This is too long.")
	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	status(t, "a supplier none is", b.do(http.MethodPost, ui.NewInvoicePath, form(url.Values{ui.FieldNewInvSupplier: {"Nobody"}})),
		http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, c.partners)
	c.st.routes["GET /v1/accounts"] = answer(200, `{"items":[]}`)
	c.st.routes["GET /v1/cost-centers"] = answer(200, `{"items":[]}`)
	holds(t, "codes none has", b.do(http.MethodPost, ui.NewInvoicePath, form(nil)).page(t).mainText(), "No cost center of the company has this code.")
	c.st.routes["GET /v1/accounts"] = answer(500, problemJSON(500, "platform.internal"))
	c.st.routes["GET /v1/cost-centers"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "codes unread", b.do(http.MethodPost, ui.NewInvoicePath, form(nil)), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/accounts"] = answer(200, `{"items":[`+masterAccountJSON(uuid.New(), "6420", "expense", "active", c.company)+`]}`)
	c.st.routes["POST /v1/supplier-invoices"] = answer(409, problemJSON(409, "payables.duplicate_invoice"))
	r = b.do(http.MethodPost, ui.NewInvoicePath, form(url.Values{ui.FieldNewInvCenter: {""}, ui.FieldNewInvText: {""}, ui.FieldNewInvTaxCode: {""}}))
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The invoice was not entered")
	b2 := newPayablesStub(permReadInvoices)
	_, other, otherToken := stubStack(t, b2.st)
	status(t, "the form barred", other.get(ui.NewInvoicePath), http.StatusForbidden)
	status(t, "a send barred", other.do(http.MethodPost, ui.NewInvoicePath, url.Values{"csrf_token": {otherToken}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusForbidden)
}

// TestICBillingsStubbed: the billings to the person's companies are
// listed with their entry; entered, the invoice's page says so; refused
// (entered before), the list says why and is still shown; a person who
// may not enter invoices sees no entry; a filter not valid and the API's
// refusal are said.
func TestICBillingsStubbed(t *testing.T) {
	c := newPayablesStub(payablesEverything...)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.ICBillingsPath + "?company=" + c.company.String())
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "BD000001", "AE01", "PO000042", "320.00", "Enter as supplier invoice")
	holds(t, "the list's breadcrumb for a person who may read supplier invoices", l.body, `href="`+ui.InvoicesPath+`"`)
	forms := l.page(t).all("form", "erp-action-form")
	if len(forms) != 1 {
		t.Fatalf("the list: got %d entry forms, want 1", len(forms))
	}
	var action string
	for _, a := range forms[0].Attr {
		if a.Key == "action" {
			action = a.Val
		}
	}
	key := formValues(forms[0]).Get(ui.FieldIdempotency)
	invoice := uuid.New()
	var got sentCall
	c.st.routes["POST /v1/intercompany-billings/"] = receive(&got, 201, invoiceJSON(invoice))
	r := b.do(http.MethodPost, action, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {key}})
	if r.status != http.StatusSeeOther || r.location() != invoicePath(invoice)+"?done=billing_entered" || got.key != key {
		t.Fatalf("the entry: got %d to %q with key %q", r.status, r.location(), got.key)
	}
	c.st.routes["POST /v1/intercompany-billings/"] = answer(409, problemJSON(409, "payables.intercompany_billing_entered"))
	r = b.do(http.MethodPost, action, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {key}})
	status(t, "entered before", r, http.StatusConflict)
	holds(t, "entered before", r.page(t).mainText(), "The billing was not entered", "BD000001")
	status(t, "an entry naming none", b.do(http.MethodPost, ui.ICBillingsPath+"/x/enter", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "a filter not valid", b.get(ui.ICBillingsPath+"?legal_entity_id=x"), http.StatusBadRequest)
	c.st.routes["GET /v1/intercompany-billings"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "refused", b.get(ui.ICBillingsPath), http.StatusForbidden)
	c.st.routes["GET /v1/intercompany-billings"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.ICBillingsPath), http.StatusServiceUnavailable)
	reader := newPayablesStub(permReadBillings)
	_, rb, _ := stubStack(t, reader.st)
	if strings.Contains(rb.get(ui.ICBillingsPath).body, "Enter as supplier invoice") {
		t.Error("a reader: got the entry offered")
	}
}
