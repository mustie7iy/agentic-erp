package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderData are the orders of purchaseOrdersStack: one released through
// GR/IR with 4 of its 10 EA received and a parked invoice of them, a
// draft below the first release tier and one above it.
type orderData struct {
	received, small, large uuid.UUID
	number                 string // the received order's
}

// purchaseOrdersStack is the workspace in front of a configured tenant
// whose company 2000 has a GR/IR account and whose approver may read,
// create and release orders, read receipts, invoices and the ledger.
func purchaseOrdersStack(t *testing.T) (*stack, *orderData) {
	t.Helper()
	d := &orderData{}
	permissions := append([]string{"procurement.order.create", "procurement.order.release", "procurement.receipt.post"}, fixture.InvoicePermissions...)
	s := newStack(t, stackOptions{permissions: permissions, extend: fixture.GRIRAccounts, seed: func(f fixture.Env) {
		draft := func(quantity string) (uuid.UUID, string) {
			o, _ := f.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR",
				"order_date": "2026-03-01", "items": [{"description": "Paper", "quantity": {"value": %q, "unit": "EA"},
				"unit_price": {"amount": "12.00", "currency": "EUR"}, "account_id": %q, "tax_code": "V1"}]}`, f.DE, f.Supplier, quantity,
				f.Account(t, "2000", "520000")), "")
			return uuid.MustParse(o["id"].(string)), o["document_number"].(string)
		}
		d.received, d.number = draft("10")
		path := "/v1/purchase-orders/" + d.received.String()
		_, tag := f.Must(200, "GET", path, "", "")
		f.Must(200, "POST", path+":release", "", tag)
		f.Must(201, "POST", "/v1/goods-receipts", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-05", "posting_date": "2026-03-05",
			"items": [{"purchase_order_id": %q, "po_item_no": 1, "quantity": {"value": "4", "unit": "EA"}}]}`, f.DE, d.received), "")
		f.SupplierInvoice(t, f.Supplier, "INV-7", "57.12", "9.12", fixture.POItem(d.received, 1, "4", "EA", "48.00"))
		d.small, _ = draft("10")
		d.large, _ = draft("200")
	}})
	return s, d
}

// decideOrderAs posts the decision's form as the order's page offers it,
// its box ticked with confirm.
func decideOrderAs(b *browser, id uuid.UUID, verb string, confirm bool) response {
	b.s.t.Helper()
	form := poForm(b.get(purchaseOrderPath(id)).page(b.s.t), id, verb)
	if form == nil {
		b.s.t.Fatalf("the order's page offers no %s", verb)
	}
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, "if_match": {field(form, "if_match")}, "idempotency_key": {field(form, "idempotency_key")}}
	if confirm {
		v.Set(ui.FieldPOConfirm, "true")
	}
	return b.do(http.MethodPost, purchaseOrderPath(id)+"/"+verb, v)
}

// TestPurchaseOrders: against the real API, the list finds the orders
// with their supplier and company by name; an order's page shows its
// items, its receipt and its decisions; its match shows what the API
// holds of each item, the GR/IR position with it; its document is
// downloaded as text. Each route calls only the operations its
// inventory lists.
func TestPurchaseOrders(t *testing.T) {
	s, d := purchaseOrdersStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	l := b.get("/purchasing/orders?status=released&document_number=" + d.number)
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), d.number+" BP90000001 (BP90000001)", "2026-03-01 Released 120.00 EUR", "New purchase order")
	inventoried(t, "GET /purchasing/orders", rec.take())
	if got := len(b.get("/purchasing/orders?status=draft").page(t).rows()); got != 2 {
		t.Errorf("the drafts: got %d rows, want 2", got)
	}

	rec.take()
	p := b.get(purchaseOrderPath(d.received))
	status(t, "the order", p, http.StatusOK)
	holds(t, "the order", p.page(t).mainText(), "Purchase order "+d.number+" Released", "Supplier BP90000001 (BP90000001)", "Through GR/IR",
		"1 Paper 10 EA 12.00 EUR 1 V1", "2026-03-05 101 1 4 EA", "No down payment was requested", "No change to this order was requested", "Close the order",
		"Cancel the order")
	inventoried(t, "GET /purchasing/orders/{id}", rec.take())

	m := b.get(ui.PurchaseOrderMatchPath(d.received.String()))
	status(t, "the match", m, http.StatusOK)
	holds(t, "the match", m.page(t).mainText(), "1 Paper 10 EA 4 EA 6 EA 0 EA (48.00) EUR", "2026-03-05 101 1 4 EA", "INV-7 2026-03-10 Parked 1 4 EA 48.00 EUR")
	inventoried(t, "GET /purchasing/orders/{id}/match", rec.take())

	doc := b.get(ui.PurchaseOrderDocumentPath(d.received.String()))
	status(t, "the document", doc, http.StatusOK)
	if !strings.Contains(doc.body, d.number) || !strings.Contains(doc.body, "Paper") || !strings.HasPrefix(doc.header.Get("Content-Disposition"), "attachment") {
		t.Errorf("the document: got %q as %q, want the order's text as a file", doc.body, doc.header.Get("Content-Disposition"))
	}
	inventoried(t, "GET /purchasing/orders/{id}/document", rec.take())
	status(t, "a draft's document", b.get(ui.PurchaseOrderDocumentPath(d.small.String())), http.StatusConflict)
}

// TestPurchaseOrderDecisions: against the real API, a draft below the
// first release tier is released at once and then closed, one above it
// waits for its approval and is cancelled; an order with a goods receipt
// is not cancelled, and the page says why. Each decision's route calls
// only the operations its inventory lists.
func TestPurchaseOrderDecisions(t *testing.T) {
	s, d := purchaseOrdersStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	said := func(what string, r response, id uuid.UUID, done string, wants ...string) {
		t.Helper()
		if r.status != http.StatusSeeOther || r.location() != purchaseOrderPath(id)+"?done="+done {
			t.Fatalf("%s: got %d to %q: %s", what, r.status, r.location(), r.body)
		}
		holds(t, what, b.get(r.location()).page(t).mainText(), wants...)
	}
	holds(t, "a draft", b.get(purchaseOrderPath(d.small)).page(t).mainText(), "Draft", "Change the order", "Release the order")
	rec.take()
	r := decideOrderAs(b, d.small, ui.PORelease, false)
	inventoried(t, "POST /purchasing/orders/{id}/release", rec.take())
	said("a release", r, d.small, ui.PORelease, "Released", "The order is released.", "Through GR/IR", "Post goods receipt")

	status(t, "a closing without its box", decideOrderAs(b, d.small, ui.POClose, false), http.StatusUnprocessableEntity)
	rec.take()
	r = decideOrderAs(b, d.small, ui.POClose, true)
	inventoried(t, "POST /purchasing/orders/{id}/close", rec.take())
	said("a closing", r, d.small, ui.POClose, "Closed", "The order is closed.")
	if len(b.get(purchaseOrderPath(d.small)).page(t).all("form", "")) != 1 { // the sign-out's
		t.Error("a closed order: a decision is offered")
	}

	said("a release above the tier", decideOrderAs(b, d.large, ui.PORelease, false), d.large, poWaits, "Waiting for approval",
		"The order waits for the approval of its release.", "Open the approval request")
	rec.take()
	r = decideOrderAs(b, d.large, ui.POCancel, true)
	inventoried(t, "POST /purchasing/orders/{id}/cancel", rec.take())
	said("a cancellation", r, d.large, ui.POCancel, "Cancelled", "The order is cancelled.")

	r = decideOrderAs(b, d.received, ui.POCancel, true)
	status(t, "a received order's cancellation", r, http.StatusConflict)
	holds(t, "a received order's cancellation", r.page(t).mainText(), "The decision was refused", "Goods were received against this order", "Released")
}
