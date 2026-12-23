package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The decisions lane scrcoll added to a customer document's page, a
// draft's change and an incoming payment's application undone, on the
// API's answers from a stub behind the real sign-in.

// arPostedWith are a posted document's fields with its entry.
func arPostedWith(entry uuid.UUID) string {
	return fmt.Sprintf(`,"posting_date":"2026-10-22","journal_entry_id":%q,"journal_entry_year":2026,"journal_entry_number":"1900000001"`, entry)
}

// writtenOff is an accepted dispute case of the invoice's entry, written
// off by entry writeOff.
func writtenOff(entry, writeOff uuid.UUID) *gen.DisputeCasePage {
	c := disputeOf(uuid.New(), "accepted")
	c.Items[0].JournalEntryID, c.WriteOffJournalEntryID, c.WriteOffJournalEntryNumber = entry, gen.NewOptUUID(writeOff), gen.NewOptString("1900000077")
	other := disputeOf(uuid.New(), "accepted")
	return &gen.DisputeCasePage{Items: []gen.DisputeCase{*c, *other}}
}

// TestArInvoiceMoreStubbed: a posted invoice written off offers its
// relief and its reliefs' list, sent with what was typed, done to the
// relief made; what is wrong stays on the page; the API's refusal; a
// form that is not the page's, or no id; the cases unread leave no relief
// to offer. A posted credit memo's refund is refunds.go's (scr142).
func TestArInvoiceMoreStubbed(t *testing.T) {
	id, company, entry, writeOff := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := append([]string{permRequestRefunds, permReadDisputes}, arEverything...)
	path := ui.ArInvoicePath(id.String())
	inv := arDocStub(perms, arInvoiceJSON(id, company, "invoice", "posted", arPostedWith(entry)), `{"items":[]}`, `{"items":[]}`, company)
	inv.routes["GET /v1/dispute-cases"] = answerOf(t, writtenOff(entry, writeOff))
	reliefs := &bodies{}
	inv.routes["POST /v1/bad-debt-reliefs"] = reliefs.answering(answer(http.StatusCreated, mustJSON(t, arReliefOf())))
	_, ib, itoken := stubStack(t, inv)
	page := ib.get(path)
	holds(t, "the invoice", page.page(t).mainText(), "Claim bad debt relief", "1900000077")
	if !strings.Contains(page.body, `href="/bad-debt-reliefs?customer_invoice_id=`+id.String()) {
		t.Error("the invoice: its reliefs not linked")
	}
	for name, c := range map[string]struct {
		fields url.Values
		want   int
		says   string
	}{
		"relief":       {url.Values{"write_off": {writeOff.String()}, "tax_code": {"S5"}, "notified_on": {"2026-10-01"}}, http.StatusSeeOther, ""},
		"relief empty": {url.Values{"notified_on": {"1.10.2026"}}, http.StatusUnprocessableEntity, "Choose the write-off."},
	} {
		t.Run(name, func(t *testing.T) {
			r := arPost(ib, itoken, path+"/bad-debt-relief", c.fields)
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says, "Type the tax code.")
			}
		})
	}
	holds(t, "the relief sent", reliefs.last(), `"write_off_journal_entry_id":"`+writeOff.String(), `"tax_code":"S5"`, `"customer_notified_on":"2026-10-01"`)
	inv.routes["POST /v1/bad-debt-reliefs"] = answer(409, problemJSON(409, "ledger.period_not_open"))
	status(t, "relief refused", arPost(ib, itoken, path+"/bad-debt-relief", url.Values{"write_off": {writeOff.String()}, "tax_code": {"S5"}}),
		http.StatusConflict)
	status(t, "no id", arPost(ib, itoken, "/customer-invoices/x/bad-debt-relief", url.Values{}), http.StatusNotFound)
	status(t, "not the page's form", arPost(ib, itoken, path+"/bad-debt-relief", url.Values{"if_match": {""}}), http.StatusBadRequest)
	inv.routes["GET /v1/dispute-cases"] = answer(503, problemJSON(503, "platform.unavailable"))
	if body := ib.get(path).body; strings.Contains(body, "/bad-debt-relief\"") {
		t.Error("the cases unread: got the relief offered")
	}
}

// TestArInvoiceEditStubbed: a draft's change offered on its page, its
// form filled with the draft; sent at the draft's version as a merge
// patch replacing its items, its page next; a line added; what is wrong
// stays on the form; the API's refusal; a posted document or one another
// context entered goes to its page.
func TestArInvoiceEditStubbed(t *testing.T) {
	id, company := uuid.New(), uuid.New()
	st := arFormStub(arEverything, company)
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, company, "invoice", "draft", `,"posting_date":"2026-10-23","payment_term_code":"NT30"`))
	st.routes["GET /v1/outgoing-e-invoices"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/connectors"] = answer(200, `{"items":[]}`)
	var sent string
	st.routes["PATCH /v1/customer-invoices/"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
		sent = r.Header.Get("If-Match") + " " + string(body)
		answer(200, arInvoiceJSON(id, company, "invoice", "draft", ""))(w, r)
	}
	_, b, token := stubStack(t, st)
	path, edit := ui.ArInvoicePath(id.String()), ui.ArInvoicePath(id.String())+"/edit"
	if !strings.Contains(b.get(path).body, `href="`+edit+`"`) {
		t.Error("the draft's page: its change not linked")
	}
	form := b.get(edit)
	holds(t, "the form", form.page(t).mainText(), "Change the draft", "CI100001", "Gulf Trading")
	if !strings.Contains(form.body, `value="Consulting"`) || !strings.Contains(form.body, `value="1000.00"`) || !strings.Contains(form.body, `value="2026-10-23"`) {
		t.Error("the form: not filled with the draft")
	}
	fields := arForm(company)
	fields.Set("posting_date", "")
	fields.Set("op", "send")
	done := arPost(b, token, edit, fields)
	if done.status != http.StatusSeeOther || done.location() != path+"?done=changed" {
		t.Errorf("changed: got %d to %q, want the draft's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, `"2"`, `"posting_date":null`, `"currency":"EUR"`, `"items":[`, `"payment_term_code":"NT30"`)
	holds(t, "the page says so", b.get(path+"?done=changed").page(t).mainText(), "The draft is changed.")
	dated := arForm(company)
	dated.Set("posting_date", "2026-10-24")
	status(t, "dated", arPost(b, token, edit, dated), http.StatusSeeOther)
	holds(t, "dated sent", sent, `"posting_date":"2026-10-24"`)
	status(t, "not the draft's form", arPost(b, token, edit, url.Values{"if_match": {""}}), http.StatusBadRequest)
	add := arForm(company)
	add.Set("op", "add")
	if r := arPost(b, token, edit, add); r.status != http.StatusOK || strings.Count(r.body, `name="line_account"`) != 3 {
		t.Errorf("a line added: got %d with %d lines", r.status, strings.Count(r.body, `name="line_account"`))
	}
	wrong := arForm(company)
	wrong.Set("invoice_date", "soon")
	status(t, "wrong", arPost(b, token, edit, wrong), http.StatusUnprocessableEntity)
	st.routes["PATCH /v1/customer-invoices/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	status(t, "refused", arPost(b, token, edit, arForm(company)), http.StatusPreconditionFailed)
	status(t, "no id", b.get("/customer-invoices/x/edit"), http.StatusNotFound)
	status(t, "no id sent", arPost(b, token, "/customer-invoices/x/edit", arForm(company)), http.StatusNotFound)
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, company, "invoice", "posted", arPostedExtra()))
	if r := b.get(edit); r.status != http.StatusSeeOther || r.location() != path {
		t.Errorf("posted: got %d to %q, want its page", r.status, r.location())
	}
	status(t, "posted sent", arPost(b, token, edit, arForm(company)), http.StatusSeeOther)
	st.routes["GET /v1/customer-invoices/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "gone", b.get(edit), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.get(edit), http.StatusServiceUnavailable)
	status(t, "who am I sent", arPost(b, token, edit, arForm(company)), http.StatusServiceUnavailable)
}

// withApplications is a payment with two applications of its credit, the
// first undone, and the second too when both.
func withApplications(doc string, both bool) string {
	app := func(no int, reset string) string {
		return fmt.Sprintf(`{"application_no":%d,"posting_date":"2026-04-19","amount":%s,"difference":%s,"on_account_amount":%s,"journal_entry_id":%q,
			"journal_entry_year":2026,"journal_entry_number":"10000002%d","created_at":"2026-04-19T10:00:00Z","created_by":%q%s}`, no, moneyJSON("5.00"),
			moneyJSON("0.00"), moneyJSON("5.00"), uuid.New(), no, uuid.New(), reset)
	}
	undone := fmt.Sprintf(`,"reset":{"reason":"Wrong","journal_entry_id":%q,"journal_entry_year":2026,"journal_entry_number":"100000030",
		"created_at":"2026-04-20T10:00:00Z","created_by":%q}`, uuid.New(), uuid.New())
	second := ""
	if both {
		second = undone
	}
	return strings.Replace(doc, `"applications":[]`, `"applications":[`+app(1, undone)+`,`+app(2, second)+`]`, 1)
}

// TestArReceiptUndoStubbed: the payment's page lists its applications
// and offers to undo the latest in force; sent with its number, the
// payment's version and the reason, the page says so; no reason, a
// reason too long; the API's refusal keeps the reason; every application
// undone offers none.
func TestArReceiptUndoStubbed(t *testing.T) {
	t.Parallel()
	company, payment, statement := uuid.New(), uuid.New(), uuid.New()
	var sent string
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadReceivables, permApplyArReceipts, permReadEntries)),
		"GET /v1/incoming-payments/": answer(200, withApplications(incomingJSON(payment, company, statement, "applied", true), false)),
		"POST /v1/incoming-payments/": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body
			sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + string(body)
			answer(200, incomingJSON(payment, company, statement, "applied", true))(w, r)
		},
	}
	_, b, token := stubStack(t, &stubbed{routes: routes})
	page := b.get(arReceiptPath(payment))
	holds(t, "the page", page.page(t).mainText(), "Applications of the credit on account", "100000021", "100000022", "In force", "Undo the application")
	action := arReceiptPath(payment) + "/applications/2/reset"
	if !strings.Contains(page.body, `action="`+action+`"`) {
		t.Error("the undoing: not of the latest application in force")
	}
	done := arPost(b, token, action, url.Values{"comment": {"Applied to the wrong invoice."}})
	if done.status != http.StatusSeeOther || done.location() != arReceiptPath(payment)+"?done=undone" {
		t.Errorf("undone: got %d to %q, want the payment's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, "/applications/2:reset", `"2"`, `"reason":"Applied to the wrong invoice."`)
	for name, reason := range map[string]string{"no reason": " ", "too long": strings.Repeat("x", 201)} {
		status(t, name, arPost(b, token, action, url.Values{"comment": {reason}}), http.StatusUnprocessableEntity)
	}
	routes["POST /v1/incoming-payments/"] = answer(409, problemJSON(409, "receivables.application_not_latest"))
	refused := arPost(b, token, action, url.Values{"comment": {"Wrong invoice"}})
	status(t, "refused", refused, http.StatusConflict)
	if !strings.Contains(refused.body, "Wrong invoice") {
		t.Error("refused: the reason typed not kept")
	}
	status(t, "no number", arPost(b, token, arReceiptPath(payment)+"/applications/x/reset", url.Values{}), http.StatusNotFound)
	status(t, "no id", arPost(b, token, "/receipts/x/applications/1/reset", url.Values{}), http.StatusNotFound)
	status(t, "not the page's form", arPost(b, token, action, url.Values{"if_match": {""}}), http.StatusBadRequest)
	routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", arPost(b, token, action, url.Values{"comment": {"x"}}), http.StatusServiceUnavailable)
	routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables, permApplyArReceipts))
	routes["GET /v1/incoming-payments/"] = answer(200, withApplications(incomingJSON(payment, company, statement, "applied", true), true))
	if strings.Contains(b.get(arReceiptPath(payment)).body, "/applications/") {
		t.Error("every application undone: got one offered")
	}
}

// TestArInvoiceEditKeepsItemFields: a draft's item's cost and profit
// centres, GTIN and goods type, which the form does not hold, are sent
// back with the item at its line, so the change does not clear them; a
// line added after the draft's carries none.
func TestArInvoiceEditKeepsItemFields(t *testing.T) {
	id, company, cc, pc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	draft := strings.Replace(arInvoiceJSON(id, company, "invoice", "draft", ""), `"cost_center_code":"CC1"`,
		fmt.Sprintf(`"cost_center_code":"CC1","cost_center_id":%q,"profit_center_id":%q,"gtin":"04012345678901","goods_type":"DL8.48.3.1"`, cc, pc), 1)
	st := arFormStub(arEverything, company)
	st.routes["GET /v1/customer-invoices/"] = answer(200, draft)
	sent := &bodies{}
	st.routes["PATCH /v1/customer-invoices/"] = sent.answering(answer(200, draft))
	_, b, token := stubStack(t, st)
	fields := arForm(company)
	fields.Set("op", "send")
	for name, second := range map[string]string{"line_text": "Extra", "line_account": "400000", "line_amount": "5.00", "line_tax_code": "s5",
		"line_tax_jurisdiction": "ae-du"} {
		fields[name] = []string{fields.Get(name), second}
	}
	status(t, "changed", arPost(b, token, ui.ArInvoicePath(id.String())+"/edit", fields), http.StatusSeeOther)
	var got gen.CustomerInvoiceUpdate
	if err := json.Unmarshal([]byte(sent.last()), &got); err != nil {
		t.Fatalf("the change sent: %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items sent: got %d, want 2", len(got.Items))
	}
	first, added := got.Items[0], got.Items[1]
	if first.CostCenterID.Or(uuid.Nil) != cc || first.ProfitCenterID.Or(uuid.Nil) != pc {
		t.Errorf("the draft's item: got centres %v %v, want %v %v", first.CostCenterID, first.ProfitCenterID, cc, pc)
	}
	if first.Gtin.Or("") != "04012345678901" || first.GoodsType.Or("") != "DL8.48.3.1" {
		t.Errorf("the draft's item: got GTIN %q goods type %q, want the draft's", first.Gtin.Or(""), first.GoodsType.Or(""))
	}
	if added.CostCenterID.Set || added.Gtin.Set {
		t.Errorf("the line added: got %v %v, want none", added.CostCenterID, added.Gtin)
	}
}
