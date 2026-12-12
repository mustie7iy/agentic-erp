package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderChangeData is what orderChangeStack's tenant holds.
type orderChangeData struct {
	request         uuid.UUID    // the pending order_change approval request
	waiting, change string       // the order whose change waits for approval, and that change
	order           string       // a released order without a change
	reader          pgtest.Actor // may read orders alone
}

// orderChangeStack is the workspace in front of a configured tenant whose
// approver changes released orders of company 2000: one order whose
// change, of 100 EA of paper, waits for approval above the first tier
// (fixture.OrderChange), and one of 10 EA of paper and 5 KG of toner
// without a change; a person who may only read orders.
func orderChangeStack(t *testing.T) (*stack, *orderChangeData) {
	t.Helper()
	d := &orderChangeData{}
	s := newStack(t, stackOptions{permissions: []string{permReadOrders, permCreateOrders, permReadAccounts, permReadCenters},
		seed: func(f fixture.Env) {
			supplier := f.NewSupplier(t, "70001")
			d.request = f.OrderChange(t, supplier, "4500000901")
			asked, _ := f.Must(200, "GET", "/v1/approval-requests/"+d.request.String(), "", "")
			parts := strings.Split(asked["object_resource"].(string), "/") // /v1/purchase-orders/{id}/changes/{change_id}
			d.waiting, d.change = parts[3], parts[5]
			d.order = f.Order(t, supplier, "4500000902").String()
			d.reader = roleHolder(t, f, "reader", permReadOrders)
		}})
	return s, d
}

// sendOrderChange opens the form at path as the browser's person and sends it
// with change's values over those it holds; it returns the answer.
func sendOrderChange(b *browser, path string, change url.Values) response {
	b.s.t.Helper()
	form := formTo(b.get(path).page(b.s.t), path)
	if form == nil {
		b.s.t.Fatalf("%s: got no form", path)
	}
	sent := url.Values{}
	for _, name := range append(append([]string{"csrf_token", "idempotency_key", "if_match", "reason", "order_date", "payment_term_code"},
		ui.POChangeItemFields...), ui.POChangeAddFields...) {
		sent[name] = valuesOf(form, name)
	}
	for k, vs := range change {
		sent[k] = vs
	}
	return b.do(http.MethodPost, path, sent)
}

// TestOrderChanges: against the real API, an order's list shows its
// change waiting for approval, whose page links to the request; a change
// that lowers the toner is drafted from the form with the totals the API
// computed, changed, and applied at once when submitted, the order then
// reading as it; a second, adding an item whose account is looked up, is
// cancelled; a second change of an order that has one open and a cost
// center no list holds are refused on the form; a reader gets no form.
// Each route calls only what its inventory lists.
func TestOrderChanges(t *testing.T) {
	t.Parallel()
	s, d := orderChangeStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	const changes, one = "/purchasing/orders/{id}/changes", "/purchasing/orders/{id}/changes/{change}"

	list := b.get(ui.PurchaseOrderChangesPath(d.waiting))
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), "4500000901", "Paper for the whole year Waiting for approval 1 – 135.00 EUR 1,215.00 EUR")
	inventoried(t, "GET "+changes, rec.take())
	waiting := b.get(ui.PurchaseOrderChangePath(d.waiting, d.change))
	status(t, "the change waiting", waiting, http.StatusOK)
	holds(t, "the change waiting", waiting.page(t).mainText(), "Waiting for approval", "Total after 1,215.00 EUR", "1 Order now Paper 10 EA 12.00 EUR 1 V1",
		"1 This change Paper 100 EA 12.00 EUR 1 V1", "520000", "Open the approval request")
	if !strings.Contains(waiting.body, `href="/approvals/`+d.request.String()+`"`) {
		t.Error("the change waiting: got no link to its approval request")
	}
	if formTo(waiting.page(t), ui.PurchaseOrderChangePath(d.waiting, d.change)+"/submit") != nil {
		t.Error("the change waiting: got its submission offered, want none")
	}
	inventoried(t, "GET "+one, rec.take())

	form := ui.NewPurchaseOrderChangePath(d.order)
	status(t, "the form", b.get(form), http.StatusOK)
	inventoried(t, "GET "+changes+"/new", rec.take())
	second := sendOrderChange(b, ui.NewPurchaseOrderChangePath(d.waiting), url.Values{"reason": {"More toner"}})
	status(t, "a second open change", second, http.StatusConflict)
	holds(t, "a second open change", second.page(t).mainText(), "The change was not drafted", "The order already has an open change.")
	rec.take()
	unknown := sendOrderChange(b, form, url.Values{"reason": {"Ink"}, "new_item_description": {"Ink", ""}, "new_item_quantity": {"2", ""}, "new_unit": {"EA", ""},
		"new_item_unit_price": {"9.50", ""}, "new_account": {"520000", ""}, "new_cost_center": {"CC-NONE", ""}})
	status(t, "a cost center no list holds", unknown, http.StatusUnprocessableEntity)
	holds(t, "a cost center no list holds", unknown.page(t).mainText(), "The company has no cost center with this code.")
	inventoried(t, "POST "+changes+"/new", rec.take())

	drafted := sendOrderChange(b, form, url.Values{"reason": {"Less toner"}, "item_quantity": {"10", "4"}})
	if drafted.status != http.StatusSeeOther || !strings.HasSuffix(drafted.location(), "?done=created") {
		t.Fatalf("drafted: got %d to %q, want the change's page", drafted.status, drafted.location())
	}
	inventoried(t, "POST "+changes+"/new", rec.take())
	at, _, _ := strings.Cut(drafted.location(), "?")
	draft := b.get(drafted.location())
	holds(t, "the draft", draft.page(t).mainText(), "Draft", "Less toner", "Total before 135.00 EUR", "Total after 132.00 EUR", "2 Order now Toner 5 KG",
		"2 This change Toner 4 KG", "The change is drafted.")
	rec.take()

	status(t, "the draft's form", b.get(at+"/edit"), http.StatusOK)
	inventoried(t, "GET "+one+"/edit", rec.take())
	saved := sendOrderChange(b, at+"/edit", url.Values{"item_quantity": {"10", "3"}, "payment_term_code": {"NT30"}})
	if saved.status != http.StatusSeeOther || saved.location() != at+"?done=saved" {
		t.Fatalf("saved: got %d to %q, want the change's page", saved.status, saved.location())
	}
	inventoried(t, "POST "+one+"/edit", rec.take())
	now := b.get(at).page(t)
	holds(t, "the draft saved", now.mainText(), "Total after 129.00 EUR", "2 This change Toner 3 KG")
	rec.take()
	decide := func(verb string, p page) response {
		f := formTo(p, at+"/"+verb)
		if f == nil {
			t.Fatalf("%s: got no form on the change's page", verb)
		}
		return b.do(http.MethodPost, at+"/"+verb, url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")},
			"idempotency_key": {field(f, "idempotency_key")}})
	}
	submitted := decide("submit", now)
	if submitted.status != http.StatusSeeOther || submitted.location() != at+"?done=submitted" {
		t.Fatalf("submitted: got %d to %q, want the change's page", submitted.status, submitted.location())
	}
	inventoried(t, "POST "+one+"/submit", rec.take())
	holds(t, "the change applied", b.get(submitted.location()).page(t).mainText(), "Applied", "Made revision 2", "The change is submitted.", "at revision 2",
		"2 Order now Toner 3 KG", "2 This change Toner 3 KG")

	added := sendOrderChange(b, form, url.Values{"reason": {"Ink too"}, "new_item_description": {"Ink", ""}, "new_item_quantity": {"2", ""}, "new_unit": {"EA", ""},
		"new_item_unit_price": {"9.50", ""}, "new_account": {"520000", ""}})
	if added.status != http.StatusSeeOther {
		t.Fatalf("an item added: got %d, want the change drafted: %s", added.status, added.page(t).mainText())
	}
	at, _, _ = strings.Cut(added.location(), "?")
	with := b.get(at).page(t)
	holds(t, "an item added", with.mainText(), "3 Order now Not in the order now", "3 This change Ink 2 EA 9.50 EUR", "Total after 148.00 EUR")
	rec.take()
	cancelled := decide("cancel", with)
	if cancelled.status != http.StatusSeeOther || cancelled.location() != at+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q, want the change's page", cancelled.status, cancelled.location())
	}
	inventoried(t, "POST "+one+"/cancel", rec.take())
	holds(t, "the change cancelled", b.get(cancelled.location()).page(t).mainText(), "Cancelled", "The change is cancelled.")
	stale := formTo(with, at+"/cancel") // the page as read before: its version has passed
	again := b.do(http.MethodPost, at+"/cancel", url.Values{"csrf_token": {field(stale, "csrf_token")}, "if_match": {field(stale, "if_match")},
		"idempotency_key": {uuid.NewString()}})
	status(t, "cancelled again", again, http.StatusPreconditionFailed)
	holds(t, "cancelled again", again.page(t).mainText(), "The change was not cancelled", "The change was changed meanwhile.")

	reader := s.as(d.reader)
	status(t, "a reader's list", reader.get(ui.PurchaseOrderChangesPath(d.order)), http.StatusOK)
	barred := reader.get(form)
	status(t, "a reader's form", barred, http.StatusForbidden)
	holds(t, "a reader's form", barred.page(t).mainText(), "You cannot change purchase orders")
}
