package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// salesOwn are the lane's permissions the configured tenant does not
// already hold (it reads companies and suppliers).
var salesOwn = []string{permReadSalesOrders, permWriteSalesOrders, permConfirmSalesOrders, permReleaseSalesCredit, permConfirmDeliveries,
	permReadSalesOrderBills, permBillSalesOrders, permReadSalesExposure, permWriteSalesLimits, permReadSalesQuotations}

// salesData is what salesStack's tenant holds.
type salesData struct {
	f                         fixture.Env
	customer                  uuid.UUID
	draft, open, blocked, old uuid.UUID
	viewer                    pgtest.Actor // may read orders alone
}

// salesStack is the workspace in front of a configured tenant whose
// approver sells from company 2000 to customer C1: a draft order, a
// confirmed one with nothing delivered, a confirmed one blocked for
// credit and an older one delivered in full (orders of free-text items,
// which a person confirms delivered). A viewer may only read orders.
func salesStack(t *testing.T) (*stack, *salesData) {
	t.Helper()
	d := &salesData{}
	s := newStack(t, stackOptions{permissions: salesOwn, seed: func(f fixture.Env) {
		d.f = f
		d.customer = f.Customer(t, "C1", "Contoso")
		d.draft = f.SalesOrder(t, f.DE, d.customer, "EUR", "2026-11-18", "draft", fixture.SalesItem{Net: 10000, Quantity: "2", Delivered: "0"})
		d.open = f.SalesOrder(t, f.DE, d.customer, "EUR", "2026-11-19", "confirmed", fixture.SalesItem{Key: "SVC", Net: 20000, Quantity: "4", Delivered: "0"})
		d.blocked = f.SalesOrder(t, f.DE, d.customer, "EUR", "2026-11-20", "draft", fixture.SalesItem{Net: 30000, Delivered: "0"})
		d.old = f.SalesOrder(t, f.DE, d.customer, "EUR", "2026-10-01", "confirmed", fixture.SalesItem{Net: 5000})
		// The credit check blocks an order over its customer's limit as it is
		// confirmed; the
		// block alone is what the pages read, and the database records
		// when it began.
		pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', credit_block = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, d.blocked)
		d.viewer = roleHolder(t, f, "viewer", permReadSalesOrders)
	}})
	return s, d
}

// TestSalesOrderPages: the orders' list, an order's page, its changes and
// the credit block worklist read what their inventory says, and show the
// tenant's orders.
func TestSalesOrderPages(t *testing.T) {
	s, d := salesStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	for _, tc := range []struct{ route, path, want string }{
		{"GET /sales-orders", "/sales-orders?customer_id=" + d.customer.String(), "C1 Contoso"},
		{"GET /sales-orders", "/sales-orders?status=draft&credit_block=none", "Draft"},
		{"GET /sales-orders/{id}", salesOrderPath(d.blocked), "Blocked for credit"},
		{"GET /sales-orders/{id}", salesOrderPath(d.open), "Confirm a delivery"},
		{"GET /sales-orders/{id}/changes", salesOrderPath(d.open) + "/changes", "The order has not been changed"},
		{"GET /credit-blocks", "/credit-blocks?legal_entity_id=" + d.f.DE.String(), "C1 Contoso"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, tc.path, r, http.StatusOK)
			holds(t, tc.path, r.page(t).mainText(), tc.want)
			inventoried(t, tc.route, rec.take())
		})
	}
	status(t, "an order not found", b.get(salesOrderPath(uuid.New())), http.StatusNotFound)
	rec.take()
}

// TestSalesOrderActions: a person confirms a draft, delivers a confirmed
// order's item, releases a blocked order and cancels an order with a
// reason, each landing on the order's page saying so; an order delivered
// in full is not cancelled, the page explaining why.
func TestSalesOrderActions(t *testing.T) {
	s, d := salesStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	act := func(order uuid.UUID, verb, reason string) response {
		t.Helper()
		page := salesOrderPath(order)
		form := b.get(page).page(t).form(page + "/" + verb)
		rec.take() // the page's read
		return postForm(b, form, page+"/"+verb, url.Values{"comment": {reason}})
	}
	for _, tc := range []struct {
		order        uuid.UUID
		verb, reason string
		want         string
	}{
		{d.draft, "confirm", "", "The order is confirmed."},
		{d.blocked, "release-credit", "", "The credit block is released"},
		{d.blocked, "cancel", "Customer withdrew", "The order is cancelled."},
	} {
		r := act(tc.order, tc.verb, tc.reason)
		inventoried(t, "POST /sales-orders/{id}/"+tc.verb, rec.take())
		status(t, tc.verb, r, http.StatusSeeOther)
		holds(t, tc.verb, b.get(r.location()).page(t).mainText(), tc.want)
		rec.take()
	}
	r := act(d.old, "cancel", "Too late")
	inventoried(t, "POST /sales-orders/{id}/cancel", rec.take())
	status(t, "an order delivered", r, http.StatusConflict)
	holds(t, "an order delivered", r.page(t).mainText(), "Something of the order is delivered")

	page := salesOrderPath(d.open)
	token := b.csrf()
	rec.take()
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "date": {"2026-11-20"}, "item_no": {"1"}, "unit": {"EA"},
		"quantity": {"3"}}
	r = b.do(http.MethodPost, page+"/deliveries", v)
	inventoried(t, "POST /sales-orders/{id}/deliveries", rec.take())
	status(t, "a delivery", r, http.StatusSeeOther)
	holds(t, "a delivery", b.get(r.location()).page(t).mainText(), "The delivery is confirmed.", "Quantity delivered")
	rec.take()
}

// TestSalesOrdersHidden: a person who may only read orders sees them,
// without an action, a form or the billing and exposure they may not
// read.
func TestSalesOrdersHidden(t *testing.T) {
	s, d := salesStack(t)
	b := s.as(d.viewer)
	p := b.get(salesOrderPath(d.blocked)).page(t)
	holds(t, "the viewer", p.mainText(), "Blocked for credit")
	for _, lack := range []string{`action="` + salesOrderPath(d.blocked), "The customer's credit exposure", "Billing documents", "/billing/new"} {
		if strings.Contains(p.raw, lack) {
			t.Errorf("the viewer: got %q, want none", lack)
		}
	}
}
