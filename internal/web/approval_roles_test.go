package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestRequestNamesItsDeciders: against the real API, a supplier's
// unblocking requested, its request's page names the role that decides
// it and the people who hold it today, the requester left out, as the
// requester's own list names the role; each route calls only the
// operations its inventory lists.
func TestRequestNamesItsDeciders(t *testing.T) {
	t.Parallel()
	var f fixture.Env
	s := newStack(t, stackOptions{permissions: []string{"identity.access.read"}, seed: func(env fixture.Env) { f = env }})
	b := s.browser()
	b.signIn()
	if r := decideSupplierAs(b, f.Vendor, ui.SupplierBlock, "Fraud alert"); r.status != http.StatusSeeOther {
		t.Fatalf("a block: got %d: %s", r.status, r.body)
	}
	if r := decideSupplierAs(b, f.Vendor, ui.SupplierUnblock, "Cleared by the bank"); r.status != http.StatusSeeOther {
		t.Fatalf("an unblocking: got %d: %s", r.status, r.body)
	}
	var request string
	for _, a := range b.get(supplierPath(f.Vendor)).page(t).all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, ui.ApprovalsPath+"/") {
			request = href
		}
	}
	if request == "" {
		t.Fatal("the supplier's page: no link to the unblocking's request")
	}
	rec := recordCalls(t, s)
	p := b.get(request)
	status(t, "the request", p, http.StatusOK)
	inventoried(t, "GET /approvals/{id}", rec.take())
	main := p.page(t).mainText()
	// approver1 asked and holds the role too: left out, approver2 alone
	// named.
	holds(t, "the request", main, "Requested by approver1", "Step 1 of 1 · decided by vendor_master_approver",
		"Step 1 · Decided by vendor_master_approver · Approvals: 0 of 1 · Held today by approver2 Current step")
	l := b.get(ui.ListPath(ui.ApprovalsPath, map[string][]string{ui.FieldView: {ui.ViewMine}}))
	status(t, "my requests", l, http.StatusOK)
	inventoried(t, "GET /approvals", rec.take())
	holds(t, "my requests", l.page(t).mainText(), "Step 1 of 1 · vendor_master_approver")
}
