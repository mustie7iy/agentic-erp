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

// arInvoiceJSON is a customer document of company of the kind in the
// status, one item of EUR 1,000.00 with EUR 50.00 tax (extra: further
// fields, a leading comma each).
func arInvoiceJSON(id, company uuid.UUID, kind, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"CI100001","legal_entity_id":%q,"company_code":"5000","company_name":"Gulf Trading","customer_id":%q,"customer_number":"BP1",
		"customer_name":"Desert Rose","kind":%q,"invoice_date":"2026-10-22","tax_date":"2026-10-22","currency":"EUR","net_amount":%s,"tax_amount":%s,"gross_amount":%s,
		"status":%q,"items":[{"item_no":1,"description":"Consulting","account_id":%q,"account_number":"400000","account_name":"Revenue",
		"net_amount":%s,"tax_code":"S5","tax_jurisdiction":"AE-DU","tax_amount":%s,"gross_amount":%s,"cost_center_code":"CC1"}]%s}`,
		id, uuid.New(), company, uuid.New(), kind, moneyJSON("1000.00"), moneyJSON("50.00"), moneyJSON("1050.00"), status, uuid.New(),
		moneyJSON("1000.00"), moneyJSON("50.00"), moneyJSON("1050.00"), extra)
}

// arPostedExtra are a posted document's fields: its entry, term and due
// date.
func arPostedExtra() string {
	return fmt.Sprintf(`,"posting_date":"2026-10-22","payment_term_code":"NT30","net_due_date":"2026-11-21","journal_entry_id":%q,
		"journal_entry_year":2026,"journal_entry_number":"1900000001"`, uuid.New())
}

// eInvoiceJSON is the e-invoice of the document in the status, a problem
// when invalid, sent through a connector when transmission is not "".
func eInvoiceJSON(id, document uuid.UUID, status, transmission string) string {
	problems, sha, size, tr := `[]`, `"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"`, "4096", "null"
	if status != "valid" {
		problems, sha, size = `[{"rule":"einvoicing.pint_ae.buyer_trn","term":"IBT-048","message":"The buyer's TRN is missing."}]`, "null", "null"
	}
	if transmission != "" {
		tr = fmt.Sprintf(`{"connector_id":%q,"connector_name":"Evatra","operation_id":%q,"business_type":"B2B","status":%q,"provider_status":"FAILED",
			"tracking_id":"T-1","attempts":2,"resends":0,"problem":{"code":"einvoicing.provider_failed","detail":"Refused"},"next_check_at":null,
			"submitted_at":"2026-10-22T10:00:00Z","completed_at":"2026-10-22T11:00:00Z","delivery_status":"REJECTION","delivery_detail":null,
			"delivered_at":null,"delivery_outcome":"rejected","tax_data_status":"TDD_FAILED","tax_data_at":null,"tax_data_request":null,
			"follow_check_at":null,"tax_data_awaited":null,"corrected_by":null,"version":3}`, uuid.New(), uuid.New(), transmission)
	}
	return fmt.Sprintf(`{"id":%q,"customer_invoice_id":%q,"customer_invoice_number":"CI100001","source_document_id":null,"source_document_number":null,
		"legal_entity_id":%q,"company_code":"5000","company_name":"Gulf Trading","customer_id":%q,"customer_number":"BP1","customer_name":"Desert Rose",
		"kind":"credit_note","type_code":"381","transaction_type":"00000000","issue_date":"2026-10-22","currency":"AED","net_amount":%s,"tax_amount":%s,
		"gross_amount":%s,"reference_invoice_number":"CI099999","credit_note_reason":{"code":"VD","text":"Volume discount"},
		"specification":"urn:peppol:pint:billing-1@ae-1","status":%q,"problems":%s,"sha256":%s,"size":%s,"rendered_at":"2026-10-22T10:00:00Z",
		"transmission":%s,"version":1,"etag":"\"1-3\"","customer_document":"customer_invoice"}`, id, document, uuid.New(), uuid.New(), moneyJSON("1000.00"), moneyJSON("50.00"),
		moneyJSON("1050.00"), status, problems, sha, size, tr)
}

// connectorJSON is a provider connector.
func connectorJSON(id uuid.UUID, name string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"kind":"einvoice_provider","name":%q,"settings":{},"status":"active"}`, id, uuid.New(), name)
}

// arCompanies is a page of the UAE company and the German one.
func arCompanies(uae, de uuid.UUID) string {
	return `{"items":[` + companyJSON(uae, "5000", "Gulf Trading", "AE", "AED") + `,` + companyJSON(de, "2000", "Acme GmbH", "DE", "EUR") + `]}`
}

// arEverything are every permission the lane's screens hide by.
var arEverything = []string{permReadReceivables, permWriteArInvoices, permPostArInvoices, permReadEInvoices, permRenderEInvoices, permSendEInvoices,
	permReadConnectors, permReadCompanies, permReadEntries, permReadSuppliers, permReadAccounts}

// TestArInvoicesStubbed: the list from a stub behind the real sign-in: a
// page of two documents with a next page, a kind and a status the
// workspace does not know shown as they are, the filters sent as the
// API's, the new document offered by its permission; a filter that is no
// id; the list refused; the API down.
func TestArInvoicesStubbed(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadReceivables, permWriteArInvoices, permReadCompanies)),
		"GET /v1/legal-entities": answer(200, arCompanies(company, uuid.New())),
		"GET /v1/customer-invoices": answer(200, `{"items":[`+arInvoiceJSON(uuid.New(), company, "invoice", "posted", arPostedExtra())+`,`+
			arInvoiceJSON(uuid.New(), company, "rebate_memo", "archived", "")+`],"next_page_token":"n2"}`),
	}}
	_, b, _ := stubStack(t, st)
	r := b.get(ui.ArInvoicesPath + "?legal_entity_id=" + company.String() + "&kind=invoice&document_number=CI1&status=posted&page=n1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "CI100001 Invoice Desert Rose BP1 Gulf Trading 2026-10-22 2026-11-21", "rebate_memo", "archived", "New invoice or memo")
	asked := st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": company.String(), "kind": "invoice", "document_number": "CI1", "status": "posted",
		"page_token": "n1", "page_size": "25", "order_by": "invoice_date desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listCustomerInvoices %s: got %q, want %q", name, got, want)
		}
	}
	if next := nextPageOf(l, 0); !strings.Contains(next, "page=n2") {
		t.Errorf("next page: got %q, want the API's token", next)
	}
	status(t, "a customer that is no id", b.get(ui.ArInvoicesPath+"?customer_id=x"), http.StatusBadRequest)

	st.routes["GET /v1/customer-invoices"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.ArInvoicesPath), http.StatusForbidden)
	st.routes["GET /v1/customer-invoices"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(ui.ArInvoicesPath); r.status < 500 {
		t.Errorf("the API down: got %d, want a server error", r.status)
	}
}

// arDocStub is a stub of a document's page: the document as doc, the
// companies, its e-invoices as einvoices and the connectors.
func arDocStub(perms []string, doc, einvoices, connectors string, company uuid.UUID) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                  answer(200, meJSON(perms...)),
		"GET /v1/legal-entities":      answer(200, arCompanies(company, uuid.New())),
		"GET /v1/customer-invoices/":  answer(200, doc),
		"GET /v1/outgoing-e-invoices": answer(200, einvoices),
		"GET /v1/connectors":          answer(200, connectors),
	}}
}

// TestArInvoiceStubbed: a document's page: a draft with its posting; a
// posted credit memo of the UAE company with its e-invoice rendered,
// invalid, its problems listed and its render again holding the reason;
// a valid e-invoice whose submission failed, offered again through the
// provider's connectors, with its XML; why it cannot be sent (no
// permission to read connectors, none configured, unread); the panel
// refused in place; a German company's document without it; a document
// not found, refused, or no id.
func TestArInvoiceStubbed(t *testing.T) {
	t.Parallel()
	id, uae := uuid.New(), uuid.New()
	path := ui.ArInvoicePath(id.String())
	draft := arDocStub(arEverything, arInvoiceJSON(id, uae, "invoice", "draft", ""), `{"items":[]}`, `{"items":[]}`, uae)
	_, b, _ := stubStack(t, draft)
	r := b.get(path + "?done=created")
	status(t, "a draft", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a draft", p.mainText(), "Invoice", "CI100001", "Draft", "Consulting", "400000 Revenue", "S5", "AE-DU", "CC1", "1,050.00",
		"The document is entered as a draft")
	if f := p.form(ui.ArInvoiceActionPath(id.String(), ui.ArInvoicePost)); field(f, "if_match") != `"2"` {
		t.Errorf("the posting's If-Match: got %q, want the document's version", field(f, "if_match"))
	}
	if strings.Contains(r.body, "e-invoice") && strings.Contains(r.body, `action="`+path+`/e-invoice"`) {
		t.Error("a draft: got its e-invoice rendered, want no panel")
	}

	memo := arInvoiceJSON(id, uae, "credit_memo", "posted", arPostedExtra()+fmt.Sprintf(`,"reference_invoice_id":%q,"reference_invoice_number":"CI099999"`, uuid.New()))
	draft.routes["GET /v1/customer-invoices/"] = answer(200, memo)
	draft.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[`+eInvoiceJSON(uuid.New(), id, "invalid", "")+`]}`)
	r = b.get(path)
	p = r.page(t)
	holds(t, "an invalid e-invoice", p.mainText(), "Credit memo", "Invalid", "IBT-048", "The buyer's TRN is missing.", "Render again",
		"Reverse the memo", "Its journal entry", "The invoice it credits")
	if f := p.form(path + "/e-invoice"); field(f, "reason_code") != "VD" {
		t.Errorf("the render again: got reason %q, want the one the e-invoice holds", field(f, "reason_code"))
	}

	valid := `{"items":[` + eInvoiceJSON(uuid.New(), id, "valid", "failed") + `]}`
	draft.routes["GET /v1/outgoing-e-invoices"] = answer(200, valid)
	draft.routes["GET /v1/connectors"] = answer(200, `{"items":[`+connectorJSON(uuid.New(), "Evatra")+`]}`)
	r = b.get(path)
	p = r.page(t)
	holds(t, "a failed submission", p.mainText(), "Valid", "Failed", "einvoicing.provider_failed", "Refused", "REJECTION", "TDD_FAILED",
		"Rejected: correct it by a credit memo", "Send again", "Download the e-invoice")
	if f := p.form(path + "/e-invoice/send"); field(f, "if_match") != `"1-3"` {
		t.Errorf("the send's If-Match: got %q, want the e-invoice's etag", field(f, "if_match"))
	}
	if asked := st0(draft, "kind"); asked != "einvoice_provider" {
		t.Errorf("listConnectors kind: got %q, want einvoice_provider", asked)
	}

	draft.routes["GET /v1/connectors"] = answer(200, `{"items":[]}`)
	holds(t, "no connector", b.get(path).page(t).mainText(), "No e-invoicing provider connector is configured")
	draft.routes["GET /v1/connectors"] = answer(500, problemJSON(500, "platform.internal"))
	holds(t, "connectors unread", b.get(path).page(t).mainText(), "The connectors could not be read")

	draft.routes["GET /v1/outgoing-e-invoices"] = answer(403, problemJSON(403, "auth.forbidden"))
	holds(t, "the e-invoice refused", b.get(path).page(t).mainText(), "The e-invoice could not be read")
	draft.routes["GET /v1/outgoing-e-invoices"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(path); r.status < 500 {
		t.Errorf("the e-invoices down: got %d, want a server error", r.status)
	}

	draft.routes["GET /v1/customer-invoices/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "not found", b.get(path), http.StatusNotFound)
	draft.routes["GET /v1/customer-invoices/"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "refused", b.get(path), http.StatusForbidden)
	status(t, "no id", b.get(ui.ArInvoicesPath+"/x"), http.StatusNotFound)
}

// st0 is the last query's value of name the stub received.
func st0(st *stubbed, name string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := len(st.queries) - 1; i >= 0; i-- {
		if v := st.queries[i].Get(name); v != "" {
			return v
		}
	}
	return ""
}

// TestArInvoicePanelVariants: the e-invoice panel to people who may do
// less: send without reading connectors, read without rendering; none for
// a German company's document, a debit memo, or a person who may not read
// e-invoices.
func TestArInvoicePanelVariants(t *testing.T) {
	t.Parallel()
	id, uae, de := uuid.New(), uuid.New(), uuid.New()
	path := ui.ArInvoicePath(id.String())
	valid := `{"items":[` + eInvoiceJSON(uuid.New(), id, "valid", "") + `]}`
	st := arDocStub([]string{permReadReceivables, permReadEInvoices, permSendEInvoices, permReadCompanies},
		arInvoiceJSON(id, uae, "invoice", "posted", arPostedExtra()), valid, `{"items":[]}`, uae)
	st.routes["GET /v1/legal-entities"] = answer(200, arCompanies(uae, de))
	_, b, _ := stubStack(t, st)
	holds(t, "no permission to read connectors", b.get(path).page(t).mainText(), "not list the connectors")
	st.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[]}`)
	holds(t, "no permission to render", b.get(path).page(t).mainText(), "but not render it")
	for name, doc := range map[string]string{"a German company's": arInvoiceJSON(id, de, "invoice", "posted", ""),
		"a debit memo": arInvoiceJSON(id, uae, "debit_memo", "posted", "")} {
		st.routes["GET /v1/customer-invoices/"] = answer(200, doc)
		if r := b.get(path); strings.Contains(r.body, "No e-invoice is rendered") || strings.Contains(r.body, "but not render it") {
			t.Errorf("%s document: got the e-invoice panel, want none", name)
		}
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables))
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, uae, "invoice", "posted", ""))
	if r := b.get(path); strings.Contains(r.body, "E-invoice") {
		t.Error("a person who may not read e-invoices: got the panel, want none")
	}
}

// arPost posts the form fields to path with the CSRF token, a fresh key
// and If-Match "2".
func arPost(b *browser, token, path string, fields url.Values) response {
	fields.Set("csrf_token", token)
	if !fields.Has("idempotency_key") {
		fields.Set("idempotency_key", uuid.NewString())
	}
	if !fields.Has("if_match") {
		fields.Set("if_match", `"2"`)
	}
	return b.do(http.MethodPost, path, fields)
}

// TestArInvoiceActionsStubbed: posting and reversing, rendering and
// sending: each done redirects to the page saying so; what is wrong
// before the call stays on the page (a date that is no date, no reason, a
// reason too long, a reason code that is no code, no connector); the
// API's refusal is said with what was typed; a form that is not the
// page's is refused.
func TestArInvoiceActionsStubbed(t *testing.T) {
	id, uae := uuid.New(), uuid.New()
	doc := arInvoiceJSON(id, uae, "credit_memo", "posted", arPostedExtra())
	st := arDocStub(arEverything, doc, `{"items":[]}`, `{"items":[]}`, uae)
	posted := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"3"`)
		answer(200, doc)(w, nil)
	}
	st.routes["POST /v1/customer-invoices/"] = posted
	st.routes["POST /v1/outgoing-e-invoices"] = answer(201, eInvoiceJSON(uuid.New(), id, "valid", ""))
	st.routes["POST /v1/outgoing-e-invoices/"] = answer(202, operationJSON(uuid.New(), "einvoicing.send", "running", "null", ""))
	_, b, token := stubStack(t, st)
	act := func(seg string) string { return ui.ArInvoiceActionPath(id.String(), seg) }

	for name, c := range map[string]struct {
		path   string
		fields url.Values
		want   int
		says   string
	}{
		"posted":               {act(ui.ArInvoicePost), url.Values{"posting_date": {"2026-10-22"}}, http.StatusSeeOther, ""},
		"posted on its date":   {act(ui.ArInvoicePost), url.Values{}, http.StatusSeeOther, ""},
		"a posting date wrong": {act(ui.ArInvoicePost), url.Values{"posting_date": {"22.10.2026"}}, http.StatusUnprocessableEntity, ""},
		"reversed":             {act(ui.ArInvoiceReverse), url.Values{"comment": {"Twice"}}, http.StatusSeeOther, ""},
		"no reason":            {act(ui.ArInvoiceReverse), url.Values{"comment": {" "}}, http.StatusUnprocessableEntity, ""},
		"a reason too long":    {act(ui.ArInvoiceReverse), url.Values{"comment": {strings.Repeat("x", 201)}}, http.StatusUnprocessableEntity, "too long"},
		"rendered":             {act(ui.ArInvoiceEInvoice), url.Values{"reason_code": {"VD"}, "reason_text": {"Volume"}}, http.StatusSeeOther, ""},
		"an invoice rendered":  {act(ui.ArInvoiceEInvoice), url.Values{}, http.StatusSeeOther, ""},
		"a code that is none":  {act(ui.ArInvoiceEInvoice), url.Values{"reason_code": {"a b"}, "reason_text": {"x"}}, http.StatusUnprocessableEntity, ""},
		"no reason text":       {act(ui.ArInvoiceEInvoice), url.Values{"reason_code": {"VD"}}, http.StatusUnprocessableEntity, ""},
		"a text too long":      {act(ui.ArInvoiceEInvoice), url.Values{"reason_code": {"VD"}, "reason_text": {strings.Repeat("x", 501)}}, http.StatusUnprocessableEntity, ""},
		"sent": {act(ui.ArInvoiceEInvoiceSend), url.Values{"e_invoice_id": {uuid.NewString()}, "connector_id": {uuid.NewString()},
			"business_type": {"B2B"}}, http.StatusSeeOther, ""},
		"no connector":   {act(ui.ArInvoiceEInvoiceSend), url.Values{"e_invoice_id": {uuid.NewString()}}, http.StatusUnprocessableEntity, ""},
		"not the page's": {act(ui.ArInvoiceEInvoiceSend), url.Values{"e_invoice_id": {"x"}}, http.StatusBadRequest, ""},
		"no if-match":    {act(ui.ArInvoicePost), url.Values{"if_match": {""}}, http.StatusBadRequest, ""},
		"no key":         {act(ui.ArInvoiceEInvoice), url.Values{"idempotency_key": {"x"}}, http.StatusBadRequest, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := arPost(b, token, c.path, c.fields)
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.body, c.says)
			}
		})
	}
	status(t, "an action on no id", arPost(b, token, ui.ArInvoicesPath+"/x/post", url.Values{}), http.StatusNotFound)
	status(t, "a render on no id", arPost(b, token, ui.ArInvoicesPath+"/x/e-invoice", url.Values{}), http.StatusNotFound)

	st.routes["POST /v1/customer-invoices/"] = answer(409, problemJSON(409, "receivables.document_cleared"))
	r := arPost(b, token, act(ui.ArInvoiceReverse), url.Values{"comment": {"Twice"}})
	status(t, "the reversal refused", r, http.StatusConflict)
	holds(t, "the reversal refused", r.page(t).mainText(), "undo that clearing first", "Twice")
	st.routes["POST /v1/outgoing-e-invoices"] = answer(422, problemJSON(422, "einvoicing.not_a_uae_company"))
	holds(t, "the render refused", arPost(b, token, act(ui.ArInvoiceEInvoice), url.Values{}).body, "United Arab Emirates only")
	st.routes["POST /v1/outgoing-e-invoices/"] = answer(409, problemJSON(409, "einvoicing.already_transmitted"))
	holds(t, "the send refused", arPost(b, token, act(ui.ArInvoiceEInvoiceSend), url.Values{"e_invoice_id": {uuid.NewString()},
		"connector_id": {uuid.NewString()}, "business_type": {"B2G"}}).body, "sent already")
}

// TestArEInvoiceContentStubbed: the XML downloads as an attachment named
// by the document's number; no e-invoice is not found; the API's refusal
// of the list or of the content is said on a page of its own.
func TestArEInvoiceContentStubbed(t *testing.T) {
	t.Parallel()
	id, uae := uuid.New(), uuid.New()
	path := ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceEInvoiceContent)
	st := arDocStub(arEverything, "", `{"items":[`+eInvoiceJSON(uuid.New(), id, "valid", "")+`]}`, "", uae)
	st.routes["GET /v1/outgoing-e-invoices/"] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("<Invoice/>")) // a test's own stub
	}
	_, b, _ := stubStack(t, st)
	r := b.get(path)
	status(t, "the XML", r, http.StatusOK)
	if r.body != "<Invoice/>" || r.header.Get("Content-Disposition") != `attachment; filename="CI100001.xml"` {
		t.Errorf("the XML: got %q as %q, want the bytes as CI100001.xml", r.body, r.header.Get("Content-Disposition"))
	}
	st.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[`+strings.Replace(eInvoiceJSON(uuid.New(), id, "valid", ""), `"CI100001"`, `"CI/1"`, 1)+`]}`)
	if r := b.get(path); strings.Contains(r.header.Get("Content-Disposition"), "CI/1") {
		t.Errorf("a number no file name takes: got %q, want the e-invoice's id", r.header.Get("Content-Disposition"))
	}
	st.routes["GET /v1/outgoing-e-invoices/"] = answer(409, problemJSON(409, "einvoicing.document_changed"))
	holds(t, "the content refused", b.get(path).body, "no longer matches")
	st.routes["GET /v1/outgoing-e-invoices/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "the content not found", b.get(path), http.StatusNotFound)
	st.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[]}`)
	status(t, "no e-invoice", b.get(path), http.StatusNotFound)
	st.routes["GET /v1/outgoing-e-invoices"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(path), http.StatusForbidden)
	st.routes["GET /v1/outgoing-e-invoices"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(path); r.status < 500 {
		t.Errorf("the API down: got %d, want a server error", r.status)
	}
	status(t, "no id", b.get(ui.ArInvoicesPath+"/x/e-invoice/content"), http.StatusNotFound)
}

// arFormStub is a stub of the form's reads and lookups: the companies, the
// chart's page, today, the customer and the invoice by number.
func arFormStub(perms []string, company uuid.UUID) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(perms...)),
		"GET /v1/legal-entities":  answer(200, arCompanies(company, uuid.New())),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-10-22","time_zone":"Asia/Dubai"}`, company)),
		"GET /v1/accounts":        answer(200, `{"items":[`+reconciliationJSON(uuid.New(), "400000", "")+`]}`),
		"GET /v1/business-partners": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,
			"updated_at":"2026-10-22T10:00:00Z","number":"BP1","kind":"organization","name":"Desert Rose","country_code":"AE","status":"active",
			"roles":["customer"],"supplier_companies":[],"customer_companies":[],"addresses":[],"tax_identifiers":[],"extensions":{}}]}`, uuid.New(), uuid.New())),
		"GET /v1/customer-invoices": answer(200, `{"items":[`+arInvoiceJSON(uuid.New(), company, "invoice", "posted", "")+`]}`),
	}}
}

// arForm is a filled form of company: a credit memo of BP1 with one line
// of 1,000.00 on 400000 and a blank one.
func arForm(company uuid.UUID) url.Values {
	return url.Values{"legal_entity_id": {company.String()}, "kind": {"credit_memo"}, "customer": {"BP1"}, "reference_number": {"CI100001"},
		"invoice_date": {"2026-10-22"}, "currency": {"eur"}, "payment_term_code": {"NT30"}, "line_text": {"Workshop", ""},
		"line_account": {"400000", ""}, "line_amount": {"1000.00", ""}, "line_tax_code": {"s5", ""}, "line_tax_jurisdiction": {"ae-du", ""}}
}

// TestArInvoiceFormStubbed: the form offers the companies, dated the
// company's today in its currency, the chart's accounts suggested and a
// credit memo's fields from the address; a line is added; what is wrong
// stays on the form; the numbers are looked up and the document entered
// (its page next); the API's refusal of a line is said under it; a
// person who may not enter one gets no form.
func TestArInvoiceFormStubbed(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := arFormStub(arEverything, company)
	created := uuid.New()
	st.routes["POST /v1/customer-invoices"] = answer(201, arInvoiceJSON(created, company, "credit_memo", "draft", ""))
	_, b, token := stubStack(t, st)
	r := b.get(ui.NewArInvoicePath + "?" + url.Values{"legal_entity_id": {company.String()}, "kind": {"credit_memo"}, "reference_number": {"CI1"}}.Encode())
	status(t, "the form", r, http.StatusOK)
	f := r.page(t).form(ui.NewArInvoicePath)
	for name, want := range map[string]string{"invoice_date": "2026-10-22", "currency": "AED", "reference_number": "CI1"} {
		if got := field(f, name); got != want {
			t.Errorf("the form's %s: got %q, want %q", name, got, want)
		}
	}
	holds(t, "the form", r.body, `<option value="400000"`)

	added := arForm(company)
	added.Set("op", "add")
	if r := arPost(b, token, ui.NewArInvoicePath, added); strings.Count(r.body, `name="line_account"`) != 3 {
		t.Errorf("a line added: got %d lines, want 3", strings.Count(r.body, `name="line_account"`))
	}
	r = arPost(b, token, ui.NewArInvoicePath, url.Values{"legal_entity_id": {"x"}, "kind": {"odd"}, "invoice_date": {"x"}, "posting_date": {"y"},
		"payment_term_code": {strings.Repeat("T", 21)}, "line_amount": {"abc"}, "line_tax_code": {strings.Repeat("A", 21)}, "line_tax_jurisdiction": {"x"},
		"line_text": {strings.Repeat("d", 501)}})
	status(t, "everything wrong", r, http.StatusUnprocessableEntity)
	holds(t, "everything wrong", r.page(t).mainText(), "Choose the company.", "Choose the kind of document.", "Type the customer's number.",
		"Type the currency's three-letter code.", "at most 20 characters")
	status(t, "no line", arPost(b, token, ui.NewArInvoicePath, url.Values{"legal_entity_id": {company.String()}, "kind": {"invoice"},
		"customer": {"BP1"}, "invoice_date": {""}, "currency": {"EUR"}}), http.StatusUnprocessableEntity)

	r = arPost(b, token, ui.NewArInvoicePath, arForm(company))
	status(t, "entered", r, http.StatusSeeOther)
	if want := arInvoicePath(created) + "?done=created"; r.location() != want {
		t.Errorf("entered: got %q, want %q", r.location(), want)
	}

	st.routes["POST /v1/customer-invoices"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"receivables.account_not_postable",
		"errors":[{"field":"items[0].account_id","code":"not_postable","message":"Account 400000 is blocked."},{"field":"currency","code":"x","message":"y"},
		{"field":"items[9].x","code":"x","message":"z"}]}`)
	r = arPost(b, token, ui.NewArInvoicePath, arForm(company))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.body, "cannot be posted in this company", "Account 400000 is blocked.", `value="Workshop"`)

	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/customer-invoices"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/accounts"] = answer(200, `{"items":[]}`)
	holds(t, "unknown", arPost(b, token, ui.NewArInvoicePath, arForm(company)).body, "No customer has this number or a name that begins so.",
		"No invoice of this company has this number.")
	st.routes["GET /v1/business-partners"] = answer(403, problemJSON(403, "auth.forbidden"))
	st.routes["GET /v1/customer-invoices"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "lookups refused and failed", arPost(b, token, ui.NewArInvoicePath, arForm(company)), http.StatusUnprocessableEntity)
	status(t, "not the page's", arPost(b, token, ui.NewArInvoicePath, url.Values{"idempotency_key": {"x"}}), http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables))
	for name, r := range map[string]response{"the form barred": b.get(ui.NewArInvoicePath), "the send barred": arPost(b, token, ui.NewArInvoicePath, arForm(company))} {
		status(t, name, r, http.StatusForbidden)
		if strings.Contains(r.body, `name="line_account"`) {
			t.Errorf("%s: got the form, want a notice alone", name)
		}
	}
}

// TestArInvoiceLessCommon: what the other tests leave: the API down for
// who the person is on every route; a reversed memo offers no render; a
// submission still under way offers no send; a line wrong alone, and one
// whose amount is left out, keep the form.
func TestArInvoiceLessCommon(t *testing.T) {
	t.Parallel()
	id, uae := uuid.New(), uuid.New()
	path := ui.ArInvoicePath(id.String())
	st := arFormStub(arEverything, uae)
	for k, v := range arDocStub(arEverything, arInvoiceJSON(id, uae, "credit_memo", "reversed", arPostedExtra()), `{"items":[]}`, `{"items":[]}`, uae).routes {
		if _, set := st.routes[k]; !set {
			st.routes[k] = v
		}
	}
	_, b, token := stubStack(t, st)
	if r := b.get(path); strings.Contains(r.body, `action="`+path+`/e-invoice"`) {
		t.Error("a reversed memo: got its render offered, want none")
	}
	st.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[`+eInvoiceJSON(uuid.New(), id, "valid", "submitted")+`]}`)
	if r := b.get(path); strings.Contains(r.body, `action="`+path+`/e-invoice/send"`) {
		t.Error("a submission under way: got the send offered, want none")
	}
	for name, change := range map[string]url.Values{"a line wrong alone": {"line_amount": {"abc", ""}}, "no amount": {"line_amount": {"", ""}}} {
		form := arForm(uae)
		for k, v := range change {
			form[k] = v
		}
		status(t, name, arPost(b, token, ui.NewArInvoicePath, form), http.StatusUnprocessableEntity)
	}

	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	for name, r := range map[string]response{
		"the list": b.get(ui.ArInvoicesPath), "the document": b.get(path), "the form": b.get(ui.NewArInvoicePath),
		"the XML":  b.get(ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceEInvoiceContent)),
		"entered":  arPost(b, token, ui.NewArInvoicePath, arForm(uae)),
		"reversed": arPost(b, token, ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceReverse), url.Values{"comment": {"x"}}),
		"rendered": arPost(b, token, ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceEInvoice), url.Values{}),
		"sent": arPost(b, token, ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceEInvoiceSend), url.Values{"e_invoice_id": {uuid.NewString()},
			"connector_id": {uuid.NewString()}, "business_type": {"B2B"}}),
	} {
		if r.status < 500 {
			t.Errorf("%s with the API down: got %d, want a server error", name, r.status)
		}
	}
}
