package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestArInvoiceCancelStubbed: a draft a person entered offers its
// cancellation to whoever may enter documents, even without posting; one
// entered from another document does not, nor to a person who may only
// post; cancelled, the page says so; no reason or one too long is said;
// the API's refusal is said with the reason kept; a cancelled document
// shows why.
func TestArInvoiceCancelStubbed(t *testing.T) {
	id, company := uuid.New(), uuid.New()
	doc := arInvoiceJSON(id, company, "invoice", "draft", "")
	cancel := ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceCancel)
	writer := arDocStub([]string{permReadReceivables, permWriteArInvoices, permReadCompanies}, doc, `{"items":[]}`, `{"items":[]}`, company)
	writer.routes["POST /v1/customer-invoices/"] = answer(200, doc)
	_, b, token := stubStack(t, writer)
	if body := b.get(ui.ArInvoicePath(id.String())).body; !strings.Contains(body, `action="`+cancel+`"`) {
		t.Fatal("a draft for a person who may enter: got no cancellation form")
	}
	for name, c := range map[string]struct {
		reason string
		want   int
		says   string
	}{
		"cancelled":         {"Entered twice", http.StatusSeeOther, ""},
		"no reason":         {" ", http.StatusUnprocessableEntity, "Enter the reason."},
		"a reason too long": {strings.Repeat("x", 201), http.StatusUnprocessableEntity, "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			r := arPost(b, token, cancel, url.Values{"comment": {c.reason}})
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says)
			}
		})
	}
	status(t, "no version", arPost(b, token, cancel, url.Values{"comment": {"Entered twice"}, "if_match": {""}}), http.StatusBadRequest)
	writer.routes["POST /v1/customer-invoices/"] = answer(409, problemJSON(409, "receivables.invalid_status"))
	r := arPost(b, token, cancel, url.Values{"comment": {"Entered twice"}})
	status(t, "the cancellation refused", r, http.StatusConflict)
	holds(t, "the cancellation refused", r.page(t).mainText(), "Entered twice")

	cancelled := arDocStub(arEverything, arInvoiceJSON(id, company, "invoice", "cancelled", `,"cancellation_reason":"Entered twice"`), `{"items":[]}`,
		`{"items":[]}`, company)
	_, cb, _ := stubStack(t, cancelled)
	page := cb.get(ui.ArInvoicePath(id.String()))
	holds(t, "a cancelled document", page.page(t).mainText(), "Cancelled", "Cancellation", "Entered twice")
	if strings.Contains(page.body, cancel) {
		t.Error("a cancelled document: got its cancellation offered")
	}
	for name, st := range map[string]*stubbed{
		"from another document": arDocStub(arEverything, arInvoiceJSON(id, company, "invoice", "draft", `,"source_document_id":"`+uuid.NewString()+`"`),
			`{"items":[]}`, `{"items":[]}`, company),
		"a person who may only post": arDocStub([]string{permReadReceivables, permPostArInvoices, permReadCompanies}, doc, `{"items":[]}`, `{"items":[]}`,
			company),
	} {
		_, ob, _ := stubStack(t, st)
		if strings.Contains(ob.get(ui.ArInvoicePath(id.String())).body, cancel) {
			t.Errorf("%s: got the cancellation offered", name)
		}
	}
}
