package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestIntOrders: against the real API, a person who may do everything
// with internal orders creates one in company 2000 under cost center
// 1000, releases it, sets its budget with a year's, supplements it,
// transfers some of it to the released order IO-OTHER (whose budget the
// person sets first), names cost center 2000 its receiver and closes it,
// its page saying each time what was done; the list shows the order.
// Each route calls only what its inventory lists.
func TestIntOrders(t *testing.T) {
	t.Parallel()
	var company, other string
	// CostCenters gives the tenant's person ledger.cost_center.read itself and
	// the stack tenancy.org.read.
	permissions := []string{permReadIntOrders, permReadEntries, permIntOrderWrite, permIntOrderRelease, permIntOrderSettle,
		permIntOrderBudget}
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		c := f.CostCenters(t, nil)
		company, other = f.DE.String(), f.InternalOrder(t, "IO-OTHER", c.Admin, "released").String()
	}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	nf := b.get(ui.NewInternalOrderPath)
	status(t, "the new order's form", nf, http.StatusOK)
	inventoried(t, "GET /internal-orders/new", rec.take())
	created := sendInvCount(t, b, nf.page(t), ui.NewInternalOrderPath, url.Values{"legal_entity_id": {company}, "name": {"Trade fair"},
		"cost_center": {"1000"}, "code": {"io-fair"}})
	if created.status != http.StatusSeeOther || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want the order's page", created.status, created.location())
	}
	inventoried(t, "POST /internal-orders/new", rec.take())
	order := strings.TrimSuffix(created.location(), "?done=created")

	read := func(what, path string) page {
		t.Helper()
		r := b.get(path)
		status(t, what, r, http.StatusOK)
		inventoried(t, "GET /internal-orders/{id}", rec.take())
		return r.page(t)
	}
	op := read("the new order", created.location())
	holds(t, "the new order", op.mainText(), "The internal order is created.", "IO-FAIR", "Trade fair", "Created", "1000",
		"No budget is set for this order.", "The order has no settlement rule")
	act := func(what, path, pattern string, p page, more url.Values, done string) page {
		t.Helper()
		r := sendInvCount(t, b, p, path, more)
		if !strings.HasSuffix(r.location(), "?done="+done) || r.status != http.StatusSeeOther {
			t.Fatalf("%s: got %d to %q, want the page saying %s", what, r.status, r.location(), done)
		}
		inventoried(t, "POST "+pattern, rec.take())
		return read(what, r.location())
	}
	form := func(what, path, pattern string) page {
		t.Helper()
		r := b.get(path)
		status(t, what, r, http.StatusOK)
		inventoried(t, "GET "+pattern, rec.take())
		return r.page(t)
	}
	op = act("released", order+"/release", "/internal-orders/{id}/release", op, nil, "released")
	holds(t, "released", op.mainText(), "The order is released", "Released", "Close the order")

	budget := form("the budget's form", order+"/budget", "/internal-orders/{id}/budget")
	op = act("the budget", order+"/budget", "/internal-orders/{id}/budget", budget, url.Values{"amount": {"1000"}, "warn_percent": {"90"},
		"refuse_percent": {"110"}, "year_1": {"2026"}, "budget_1": {"600"}}, "budget")
	holds(t, "the budget", op.mainText(), "The budget is set.", "1,000.00 EUR", "Warning at 90%, refusal at 110%", "2026 600.00 EUR")
	change := form("the change's form", order+"/budget-change", "/internal-orders/{id}/budget-change")
	op = act("a supplement", order+"/budget-change", "/internal-orders/{id}/budget-change", change, url.Values{"kind": {"supplement"},
		"amount": {"200"}, "text": {"More stands"}}, "changed")
	holds(t, "a supplement", op.mainText(), "The budget is changed.", "1,200.00 EUR", "Supplement", "More stands")

	there := form("the other's budget", intOrderPath(uuid.MustParse(other))+"/budget", "/internal-orders/{id}/budget")
	status(t, "the other's budget", sendInvCount(t, b, there, intOrderPath(uuid.MustParse(other))+"/budget", url.Values{"amount": {"100"}}),
		http.StatusSeeOther)
	rec.take()
	transfer := form("the transfer's form", order+"/budget-transfer", "/internal-orders/{id}/budget-transfer")
	op = act("a transfer", order+"/budget-transfer", "/internal-orders/{id}/budget-transfer", transfer, url.Values{"receiving_order": {"io-other"},
		"amount": {"150"}}, "transferred")
	holds(t, "a transfer", op.mainText(), "The budget is transferred.", "1,050.00 EUR", "Transfer out", "IO-OTHER")
	if !linked(op, intOrderPath(uuid.MustParse(other))) {
		t.Error("a transfer: got no link to the other order")
	}

	rule := form("the rule's form", order+"/settlement-rule", "/internal-orders/{id}/settlement-rule")
	op = act("the rule", order+"/settlement-rule", "/internal-orders/{id}/settlement-rule", rule, url.Values{"cost_center": {"2000"}}, "rule")
	holds(t, "the rule", op.mainText(), "The settlement rule is set.", "Receiving cost center 2000")
	op = act("closed", order+"/close", "/internal-orders/{id}/close", op, nil, "closed")
	holds(t, "closed", op.mainText(), "The order is closed.", "Closed")

	list := b.get(ui.IntOrdersFor(url.Values{"status": {ui.IntOrderStatusAll}, "legal_entity_id": {company}}))
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /internal-orders", rec.take())
	holds(t, "the list", list.page(t).mainText(), "IO-FAIR Trade fair", "Closed", "IO-OTHER")
}
