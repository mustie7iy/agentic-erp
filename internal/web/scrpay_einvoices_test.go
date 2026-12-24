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

// aed is an amount in dirhams, as the API gives it.
func aed(a string) string { return `{"amount":"` + a + `","currency":"AED"}` }

// einvoiceJSON is a received document in the status with its extra
// fields (a leading comma each); company "" is one addressed to none.
func einvoiceJSON(id uuid.UUID, company, status, extra string) string {
	owner := `"legal_entity_id":null,"company_code":null,"company_name":null`
	if company != "" {
		owner = fmt.Sprintf(`"legal_entity_id":%q,"company_code":"AE01","company_name":"Maple Gulf"`, company)
	}
	return fmt.Sprintf(`{"id":%q,"connector_id":%q,"connector_name":"Evatra","message_id":"MSG-1","receiver":"0235:1",%s,"status":%q,
		"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","size":2048,"fetch_operation_id":%q,"received_at":"2026-12-01T10:00:00Z","acknowledged_at":null,"changed_sha256":null,
		"changed_at":null,"changed_fetch_operation_id":null,"version":2%s}`, id, uuid.NewString(), owner, status, uuid.NewString(), extra)
}

// heldExtra are a held document's facts: read, valid, its entering
// refused for want of an order, its supplier and amount known.
func heldExtra(supplier uuid.UUID) string {
	return fmt.Sprintf(`,"processed_at":"2026-12-01T10:00:01Z","validated_against":"PINT AE 1.0.4","problem_code":"payables.capture_needs_order",
		"problem_detail":"No order named","document_number":"INV-7","document_kind":"380","issue_date":"2026-11-30","currency":"AED",
		"gross_amount":%s,"specification":"urn:pint:ae","supplier_id":%q,"supplier_name":"Desert Co"`, aed("1050.00"), supplier)
}

// outgoingJSON is an outgoing e-invoice transmitted with its tax data
// document in the status; "" for one not sent.
func outgoingJSON(id, invoice uuid.UUID, taxData string, extra string) string {
	tr := "null"
	if taxData != "" {
		tr = fmt.Sprintf(`{"connector_id":%q,"connector_name":"Evatra","operation_id":%q,"business_type":"B2B","status":"completed",
			"provider_status":"DELIVERED","tracking_id":"T1","attempts":1,"resends":0,"problem":{"code":"x","detail":"y"},"next_check_at":null,
			"submitted_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:05:00Z","delivery_status":null,"delivery_detail":null,"delivered_at":null,
			"delivery_outcome":"accepted","tax_data_status":%q,"tax_data_at":"2026-12-01T11:00:00Z","tax_data_request":null,"follow_check_at":null,
			"tax_data_awaited":null,"corrected_by":null,"version":3}`, uuid.NewString(), uuid.NewString(), taxData)
	}
	return fmt.Sprintf(`{"id":%q,"customer_invoice_id":%q,"customer_invoice_number":"CI000001","source_document_id":null,"source_document_number":null,
		"legal_entity_id":%q,"company_code":"AE01","company_name":"Maple Gulf","customer_id":%q,"customer_number":"BP2","customer_name":"Buyer",
		"kind":"invoice","type_code":"380","transaction_type":"00000000","issue_date":"2026-12-01","currency":"AED","net_amount":%s,"tax_amount":%s,
		"gross_amount":%s,"reference_invoice_number":null,"specification":"urn:pint:ae","status":"valid","problems":[{"rule":"BR-1","term":"IBT-1","message":"missing"}],
		"sha256":null,"size":null,"rendered_at":"2026-12-01T09:00:00Z","transmission":%s,"version":4,"etag":"\"4\"","customer_document":"customer_invoice"%s}`,
		id, invoice, uuid.NewString(), uuid.NewString(), aed("1000.00"), aed("50.00"), aed("1050.00"), tr, extra)
}

// einvStub is the API of a UAE company with a held received document, one
// entered, and a transmitted outgoing e-invoice whose tax data failed.
type einvStub struct {
	st                            *stubbed
	company, held, out, supplier  uuid.UUID
	heldPath, outPath, connectors string
}

func newEInvStub(permissions ...string) *einvStub {
	u := uuid.New
	c := &einvStub{company: u(), held: u(), out: u(), supplier: u()}
	c.heldPath, c.outPath = ui.EInvoicePath(c.held.String()), ui.OutgoingEInvoicePath(c.out.String())
	held := einvoiceJSON(c.held, c.company.String(), "held", heldExtra(c.supplier))
	entered := einvoiceJSON(u(), "", "entered", fmt.Sprintf(`,"supplier_invoice_id":%q,"supplier_invoice_number":"5100000001","resolution":"linked",
		"resolved_at":"2026-12-02T10:00:00Z","dismissal_reason":"x","entered_at":"2026-12-02T10:00:00Z"`, u()))
	c.connectors = `{"items":[` + connectorJSON(u(), "Evatra") + `]}`
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                   answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities":       answer(200, `{"items":[`+companyJSON(c.company, "AE01", "Maple Gulf", "AE", "AED")+`]}`),
		"GET /v1/legal-entities/":      answer(200, `{"legal_entity_id":"`+c.company.String()+`","date":"2026-12-01","time_zone":"Asia/Dubai"}`),
		"GET /v1/e-invoices":           answer(200, `{"items":[`+held+`,`+entered+`],"next_page_token":"e2"}`),
		"GET /v1/e-invoices/":          answer(200, held),
		"GET /v1/connectors":           answer(200, c.connectors),
		"GET /v1/outgoing-e-invoices":  answer(200, `{"items":[`+outgoingJSON(c.out, u(), "TDD_FAILED", "")+`,`+outgoingJSON(u(), u(), "", "")+`],"next_page_token":"o2"}`),
		"GET /v1/outgoing-e-invoices/": answer(200, outgoingJSON(c.out, u(), "TDD_FAILED", "")),
		"GET /v1/supplier-invoices":    answer(200, `{"items":[`+invoiceJSON(u())+`]}`),
		"GET /v1/e-invoice-transmission-deadlines": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"AE01","company_name":"Maple Gulf",
			"key_date":"2026-12-01","issued_from":"2026-09-02","count":2,"overdue_count":1,"items":[
			{"customer_invoice_id":%q,"customer_invoice_number":"CI000001","kind":"invoice","issue_date":"2026-11-01","deadline":"2026-11-19","overdue":true,
			"business_days_left":-8,"customer_id":%q,"customer_number":"BP2","customer_name":"Buyer","gross_amount":%s,"outgoing_einvoice_id":%q,
			"einvoice_status":"invalid","transmission_status":null},
			{"customer_invoice_id":%q,"customer_invoice_number":"CI000002","kind":"credit_memo","issue_date":"2026-11-28","deadline":"2026-12-18","overdue":false,
			"business_days_left":13,"customer_id":%q,"customer_number":"BP2","customer_name":"Buyer","gross_amount":%s,"outgoing_einvoice_id":null,
			"einvoice_status":null,"transmission_status":null}],"next_page_token":"d2"}`, c.company, u(), u(), aed("1050.00"), c.out, u(), u(), aed("-50.00"))),
	}}
	return c
}

// einvEverything are the permissions of a person who may do all the
// e-invoices area does.
var einvEverything = []string{permReadReceivedEInvoices, permManageReceivedEInvoices, permReadEInvoices, permSendEInvoices, permReadConnectors,
	permReadInvoices, permReadSuppliers, permReadCompanies, permReadOperations, permReadReceivables}

// TestEInvoicesStubbed: the received list shows each document, its
// problem by code, the fetch from the providers' connectors, the area's
// other pages and a next page; a fetch queued says so with its job; a
// connector not chosen, or refused, is said at the fetch; a held
// document's page shows its facts, its download and its three ways out,
// each sent at its version, a reason or an invoice missing stopped
// before the API, a refusal said on the page.
func TestEInvoicesStubbed(t *testing.T) {
	c := newEInvStub(einvEverything...)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.EInvoicesPath + "?status=held")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "INV-7", "AE01 Maple Gulf", "1,050.00", "Desert Co", "payables.capture_needs_order", "Fetch now",
		"Outgoing e-invoices", "Transmission deadlines")
	if !strings.Contains(l.body, "page=e2") {
		t.Error("the list: got no next page")
	}
	status(t, "a filter not valid", b.get(ui.EInvoicesPath+"?legal_entity_id=x"), http.StatusBadRequest)
	fetch := ui.EInvoicesPath + "/" + ui.EInvoiceFetch
	v := formValues(l.page(t).form(fetch))
	job := uuid.New()
	var got sentCall
	c.st.routes["POST /v1/e-invoices:fetch"] = receive(&got, 202, operationJSON(job, "einvoicing.fetch", "pending", "null", ""))
	r := b.do(http.MethodPost, fetch, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)},
		ui.FieldEInvConnector: {v.Get(ui.FieldEInvConnector)}})
	if r.status != http.StatusSeeOther || !strings.Contains(got.body, v.Get(ui.FieldEInvConnector)) {
		t.Fatalf("the fetch: got %d with %s", r.status, got.body)
	}
	done := b.follow(r.location())
	holds(t, "the fetch done", done.page(t).mainText(), "The fetch is queued.")
	if !strings.Contains(done.body, `href="`+ui.OversightJobPath(job.String())+`"`) {
		t.Error("the fetch done: got no link to its job")
	}
	r = b.do(http.MethodPost, fetch, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldEInvConnector: {""}})
	status(t, "no connector", r, http.StatusUnprocessableEntity)
	holds(t, "no connector", r.page(t).mainText(), "Choose the connector.")
	c.st.routes["POST /v1/e-invoices:fetch"] = answer(422, problemJSON(422, "integration.connector_disabled"))
	r = b.do(http.MethodPost, fetch, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldEInvConnector: {uuid.NewString()}})
	status(t, "a fetch refused", r, http.StatusUnprocessableEntity)
	holds(t, "a fetch refused", r.page(t).mainText(), "The fetch was not started", "The connector is disabled.")
	heldCases(t, c, b, token)
}

// heldCases are a held document's page and its ways out.
func heldCases(t *testing.T, c *einvStub, b *browser, token string) {
	t.Helper()
	doc := b.get(c.heldPath + "?done=held")
	status(t, "the held document", doc, http.StatusOK)
	holds(t, "the held document", doc.page(t).mainText(), "INV-7", "No order named", "urn:pint:ae", "Evatra", "Enter again", "Link the invoice",
		"Dismiss the e-invoice", "still held")
	if !strings.Contains(doc.body, `href="`+c.heldPath+`/content"`) || !strings.Contains(doc.body, `href="/suppliers/`+c.supplier.String()+`"`) {
		t.Error("the held document: got no download or no supplier link")
	}
	retry := c.heldPath + "/" + ui.EInvoiceRetry
	v := formValues(doc.page(t).form(retry))
	sent := func(extra url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {uuid.NewString()}}
		for k, val := range extra {
			out[k] = val
		}
		return out
	}
	var got sentCall
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":retry"] = receive(&got, 200, einvoiceJSON(c.held, c.company.String(), "entered", ""))
	r := b.do(http.MethodPost, retry, sent(nil))
	if r.location() != c.heldPath+"?done=entered" || got.ifMatch != `"2"` {
		t.Errorf("the retry: got %q at %q", r.location(), got.ifMatch)
	}
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":retry"] = answer(200, einvoiceJSON(c.held, c.company.String(), "held", ""))
	if r = b.do(http.MethodPost, retry, sent(nil)); r.location() != c.heldPath+"?done=held" {
		t.Errorf("a retry still held: got %q", r.location())
	}
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":retry"] = answer(409, problemJSON(409, "einvoicing.einvoice_not_held"))
	holds(t, "a retry refused", b.do(http.MethodPost, retry, sent(nil)).page(t).mainText(), "no longer held")
	dismiss := c.heldPath + "/" + ui.EInvoiceDismiss
	status(t, "no reason", b.do(http.MethodPost, dismiss, sent(url.Values{ui.FieldComment: {""}})), http.StatusUnprocessableEntity)
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":dismiss"] = receive(&got, 200, einvoiceJSON(c.held, c.company.String(), "dismissed", ""))
	if r = b.do(http.MethodPost, dismiss, sent(url.Values{ui.FieldComment: {"Sent twice"}})); r.location() != c.heldPath+"?done=dismissed" ||
		got.body != `{"reason":"Sent twice"}` {
		t.Errorf("the dismissal: got %q with %s", r.location(), got.body)
	}
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":dismiss"] = answer(409, problemJSON(409, "einvoicing.einvoice_not_held"))
	status(t, "a dismissal refused", b.do(http.MethodPost, dismiss, sent(url.Values{ui.FieldComment: {"x"}})), http.StatusConflict)
	link := c.heldPath + "/" + ui.EInvoiceLink
	holds(t, "no invoice", b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {""}})).page(t).mainText(), "Enter the invoice's document number.")
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":link"] = receive(&got, 200, einvoiceJSON(c.held, c.company.String(), "entered", ""))
	if r = b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {"5100000001"}, ui.FieldCompany: {c.company.String()}})); r.location() != c.heldPath+"?done=linked" ||
		!strings.Contains(got.body, "supplier_invoice_id") {
		t.Errorf("the link: got %q with %s", r.location(), got.body)
	}
	id := uuid.New()
	if b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {id.String()}})); !strings.Contains(got.body, id.String()) {
		t.Errorf("a link by id: got %s", got.body)
	}
	c.st.routes["POST /v1/e-invoices/"+c.held.String()+":link"] = answer(422, problemJSON(422, "einvoicing.link_mismatch"))
	holds(t, "a link refused", b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {"5100000001"}})).page(t).mainText(), "does not match")
	c.st.routes["GET /v1/supplier-invoices"] = answer(200, `{"items":[]}`)
	holds(t, "an invoice none has", b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {"9"}})).page(t).mainText(), "No supplier invoice")
	c.st.routes["GET /v1/supplier-invoices"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "invoices unread", b.do(http.MethodPost, link, sent(url.Values{ui.FieldEInvInvoice: {"9"}})), http.StatusUnprocessableEntity)
	status(t, "a way out naming none", b.do(http.MethodPost, ui.EInvoicesPath+"/x/retry", sent(nil)), http.StatusNotFound)
	status(t, "an address naming none", b.get(ui.EInvoicesPath+"/x"), http.StatusNotFound)
	c.st.routes["GET /v1/e-invoices/"+c.held.String()+"/content"] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("<Invoice/>")) // a test's own stub
	}
	d := b.get(c.heldPath + "/content")
	if d.status != http.StatusOK || d.body != "<Invoice/>" || !strings.Contains(d.header.Get("Content-Disposition"), "attachment") {
		t.Errorf("the download: got %d %q", d.status, d.body)
	}
	c.st.routes["GET /v1/e-invoices/"+c.held.String()+"/content"] = answer(409, problemJSON(409, "einvoicing.document_changed"))
	holds(t, "a download refused", b.get(c.heldPath+"/content").page(t).mainText(), "no longer match")
	status(t, "a download naming none", b.get(ui.EInvoicesPath+"/x/content"), http.StatusNotFound)
}

// TestEInvoicesOther: a person who reads only outgoing e-invoices is led
// to them; one who may not read connectors, or whose connectors cannot be
// read or are none, is told why there is no fetch; one who may not manage
// sees no fetch and a held document without its ways out; the API's
// refusals of the list and of a document are said.
func TestEInvoicesOther(t *testing.T) {
	c := newEInvStub(permReadEInvoices)
	_, b, _ := stubStack(t, c.st)
	if r := b.get(ui.EInvoicesPath); r.status != http.StatusSeeOther || r.location() != ui.OutgoingEInvoicesPath {
		t.Errorf("an outgoing reader: got %d to %q", r.status, r.location())
	}
	m := newEInvStub(permReadReceivedEInvoices, permManageReceivedEInvoices)
	_, mb, _ := stubStack(t, m.st)
	holds(t, "no connector read", mb.get(ui.EInvoicesPath).page(t).mainText(), "permission to read connectors")
	r := newEInvStub(permReadReceivedEInvoices)
	_, rb, _ := stubStack(t, r.st)
	if doc := rb.get(r.heldPath); strings.Contains(doc.body, "Enter again") || strings.Contains(doc.body, `href="/suppliers/`) {
		t.Error("a reader: got the ways out or a supplier link offered")
	}
	k := newEInvStub(permReadReceivedEInvoices, permManageReceivedEInvoices, permReadConnectors)
	_, kb, _ := stubStack(t, k.st)
	k.st.routes["GET /v1/connectors"] = answer(200, `{"items":[]}`)
	holds(t, "no connector", kb.get(ui.EInvoicesPath).page(t).mainText(), "No e-invoicing provider connector")
	k.st.routes["GET /v1/connectors"] = answer(500, problemJSON(500, "platform.internal"))
	holds(t, "connectors unread", kb.get(ui.EInvoicesPath).page(t).mainText(), "connectors could not be read")
	if doc := kb.get(k.heldPath); strings.Contains(doc.body, "Link the invoice") {
		t.Error("a manager without the invoices' read: got the link offered")
	}
	k.st.routes["GET /v1/e-invoices"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", kb.get(ui.EInvoicesPath), http.StatusForbidden)
	k.st.routes["GET /v1/e-invoices"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", kb.get(ui.EInvoicesPath), http.StatusServiceUnavailable)
	k.st.routes["GET /v1/e-invoices/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a document gone", kb.get(k.heldPath), http.StatusNotFound)
}

// TestOutgoingEInvoicesStubbed: the outgoing list by tax data status, its
// next page and a filter not valid; an e-invoice's page with its
// transmission, a failed tax data document sent again at its version
// with the job linked; a withdrawal offered on a status the API takes it
// on; refusals said; the deadlines' worklist of the only company judged
// on its today, its totals, the overdue tagged, each document linked.
func TestOutgoingEInvoicesStubbed(t *testing.T) {
	c := newEInvStub(einvEverything...)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.OutgoingEInvoicesPath + "?tax_data_status=TDD_FAILED")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "CI000001", "Buyer", "Tax data failed", "completed")
	if !strings.Contains(l.body, "page=o2") {
		t.Error("the list: got no next page")
	}
	status(t, "a filter not valid", b.get(ui.OutgoingEInvoicesPath+"?legal_entity_id=x"), http.StatusBadRequest)
	doc := b.get(c.outPath)
	holds(t, "the e-invoice", doc.page(t).mainText(), "BR-1: missing", "Evatra", "T1", "x: y", "Send again")
	if strings.Contains(doc.body, "Withdraw the tax data") {
		t.Error("the e-invoice: got a withdrawal offered on a failed document")
	}
	retry := c.outPath + "/" + ui.TaxDataRetry
	v := formValues(doc.page(t).form(retry))
	job := uuid.New()
	var got sentCall
	c.st.routes["POST /v1/outgoing-e-invoices/"+c.out.String()+":retryTaxData"] = receive(&got, 202, operationJSON(job, "einvoicing.tax_data", "pending", "null", ""))
	r := b.do(http.MethodPost, retry, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}})
	if r.status != http.StatusSeeOther || got.ifMatch != `"4"` {
		t.Fatalf("the retry: got %d at %q", r.status, got.ifMatch)
	}
	done := b.follow(r.location())
	holds(t, "the retry done", done.page(t).mainText(), "send the tax data document again is queued")
	if !strings.Contains(done.body, ui.OversightJobPath(job.String())) {
		t.Error("the retry done: got no link to its job")
	}
	c.st.routes["POST /v1/outgoing-e-invoices/"+c.out.String()+":retryTaxData"] = answer(409, problemJSON(409, "einvoicing.tax_data_request_pending"))
	r = b.do(http.MethodPost, retry, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"4"`}, ui.FieldIdempotency: {uuid.NewString()}})
	holds(t, "a retry refused", r.page(t).mainText(), "already pending")
	c.st.routes["GET /v1/outgoing-e-invoices/"] = answer(200, outgoingJSON(c.out, uuid.New(), "TDD_APPROVED", ""))
	withdraw := c.outPath + "/" + ui.TaxDataWithdraw
	doc = b.get(c.outPath)
	if !strings.Contains(doc.body, `action="`+withdraw+`"`) {
		t.Fatal("an approved document: got no withdrawal offered")
	}
	c.st.routes["POST /v1/outgoing-e-invoices/"+c.out.String()+":withdrawTaxData"] = receive(&got, 202, operationJSON(job, "einvoicing.tax_data", "pending", "null", ""))
	r = b.do(http.MethodPost, withdraw, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"4"`}, ui.FieldIdempotency: {uuid.NewString()}})
	if !strings.HasPrefix(r.location(), c.outPath+"?done=tax_withdraw") {
		t.Errorf("the withdrawal: got %q", r.location())
	}
	c.st.routes["POST /v1/outgoing-e-invoices/"+c.out.String()+":withdrawTaxData"] = answer(409, problemJSON(409, "einvoicing.not_transmitted"))
	status(t, "a withdrawal refused", b.do(http.MethodPost, withdraw, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"4"`},
		ui.FieldIdempotency: {uuid.NewString()}}), http.StatusConflict)
	status(t, "a request naming none", b.do(http.MethodPost, ui.OutgoingEInvoicesPath+"/x/"+ui.TaxDataRetry, url.Values{"csrf_token": {token}}),
		http.StatusNotFound)
	status(t, "an address naming none", b.get(ui.OutgoingEInvoicesPath+"/x"), http.StatusNotFound)
	c.st.routes["GET /v1/outgoing-e-invoices/"] = answer(200, outgoingJSON(c.out, uuid.New(), "", `,"x":1`))
	holds(t, "not sent", b.get(c.outPath).page(t).mainText(), "Not sent yet")
	deadlineCases(t, c, b)
}

// deadlineCases are the deadlines' worklist's.
func deadlineCases(t *testing.T, c *einvStub, b *browser) {
	t.Helper()
	l := b.get(ui.EInvoiceDeadlinesPath)
	status(t, "the worklist", l, http.StatusOK)
	holds(t, "the worklist", l.page(t).mainText(), "CI000001", "Overdue", "-8", "Not rendered", "Documents not transmitted")
	if !strings.Contains(l.body, `href="`+c.outPath+`"`) || !strings.Contains(l.body, "page=d2") {
		t.Error("the worklist: got no e-invoice link or no next page")
	}
	status(t, "a date that is none", b.get(ui.EInvoiceDeadlinesPath+"?key_date=soon"), http.StatusBadRequest)
	c.st.routes["GET /v1/e-invoice-transmission-deadlines"] = answer(422, problemJSON(422, "einvoicing.not_a_uae_company"))
	holds(t, "not a UAE company", b.get(ui.EInvoiceDeadlinesPath+"?key_date=2026-12-01&issued_from=2026-11-01&page=d2").page(t).mainText(),
		"not a UAE company")
	c.st.routes["GET /v1/e-invoice-transmission-deadlines"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.EInvoiceDeadlinesPath), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/outgoing-e-invoices"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the list down", b.get(ui.OutgoingEInvoicesPath), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/outgoing-e-invoices"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.OutgoingEInvoicesPath), http.StatusForbidden)
	c.st.routes["GET /v1/outgoing-e-invoices/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "an e-invoice gone", b.get(c.outPath), http.StatusNotFound)
}

// TestDeadlinesChoose: of several companies none is chosen, so the
// worklist asks for one; a person who reads only outgoing e-invoices is
// shown no way to the received ones, and no requests on a tax data
// document.
func TestDeadlinesChoose(t *testing.T) {
	c := newEInvStub(permReadEInvoices, permReadCompanies)
	c.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(uuid.New(), "AE01", "A", "AE", "AED")+`,`+companyJSON(uuid.New(), "AE02", "B", "AE", "AED")+`]}`)
	_, b, _ := stubStack(t, c.st)
	l := b.get(ui.EInvoiceDeadlinesPath)
	holds(t, "two companies", l.page(t).mainText(), "Choose a UAE company")
	if strings.Contains(l.body, `href="`+ui.EInvoicesPath+`"`+` class`) {
		t.Error("an outgoing reader: got the received list linked")
	}
	if doc := b.get(c.outPath); strings.Contains(doc.body, "Send again") || strings.Contains(doc.body, `href="/customer-invoices/`) {
		t.Error("an outgoing reader: got a request offered or the customer document linked")
	}
}
