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

// suppliersStack is the workspace in front of a configured tenant whose
// approver may read, request and change suppliers: the fixture's two
// active suppliers, the first with a bank account.
func suppliersStack(t *testing.T) (*stack, fixture.Env) {
	t.Helper()
	var env fixture.Env
	// The stack's tenant may already read, request and change suppliers,
	// read companies and read approval requests.
	s := newStack(t, stackOptions{permissions: []string{"ledger.account.read"}, seed: func(f fixture.Env) {
		env = f
		f.BankAccount(t, f.Supplier, "DE89370400440532013000", "Supplier GmbH")
	}})
	return s, env
}

// supplierIn is the supplier a redirect leads to.
func supplierIn(t *testing.T, r response) uuid.UUID {
	t.Helper()
	path, _, _ := strings.Cut(strings.TrimPrefix(r.location(), ui.SuppliersPath+"/"), "?")
	id, err := uuid.Parse(path)
	if r.status != http.StatusSeeOther || err != nil {
		t.Fatalf("got %d to %q, want a supplier's page: %s", r.status, r.location(), r.body)
	}
	return id
}

// decideSupplierAs posts the decision's form as the supplier's page
// offers it, with the reason.
func decideSupplierAs(b *browser, id uuid.UUID, verb, reason string) response {
	b.s.t.Helper()
	form := supplierForm(b.get(supplierPath(id)).page(b.s.t), id, verb)
	if form == nil {
		b.s.t.Fatalf("the supplier's page offers no %s", verb)
	}
	return b.do(http.MethodPost, supplierPath(id)+"/"+verb, url.Values{"csrf_token": {field(form, "csrf_token")}, "if_match": {field(form, "if_match")},
		"idempotency_key": {field(form, "idempotency_key")}, "comment": {reason}})
}

// TestSuppliers: against the real API, the list finds the suppliers; a
// supplier's page shows its companies by name and its bank account by its
// last characters alone; the form requests a new supplier with its
// company data, address, tax identifier and bank account, which is then
// pending with its change; a supplier is blocked at once and its
// unblocking waits for approval, a second request refused. Each route
// calls only the operations its inventory lists.
func TestSuppliers(t *testing.T) {
	t.Parallel()
	s, f := suppliersStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	l := b.get("/suppliers?name_prefix=BP9")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "BP90000001 BP90000001 US Organization Active", "BP90000002", "New supplier")
	inventoried(t, "GET /suppliers", rec.take())

	p := b.get(supplierPath(f.Supplier))
	status(t, "the supplier", p, http.StatusOK)
	holds(t, "the supplier", p.page(t).mainText(), "Supplier BP90000001 Active", "NT30", "•••• 3000 IBAN COBADEFFXXX DE Supplier GmbH Payments 2026-01-01",
		"Block the supplier")
	if strings.Contains(p.body, "DE89370400440532013000") {
		t.Error("the supplier's page: holds the account number")
	}
	inventoried(t, "GET /suppliers/{id}", rec.take())

	status(t, "the form", b.get("/suppliers/new"), http.StatusOK)
	inventoried(t, "GET /suppliers/new", rec.take())
	form := b.get("/suppliers/new").page(t).form("/suppliers/new")
	rec.take()
	v := supplierValues(field(form, "csrf_token"), f.DE)
	v.Set(ui.FieldSupplierCountry, "DE")
	v.Set(ui.FieldSupplierTaxCountry, "CA")
	v.Set(ui.FieldSupplierTaxScheme, "CA_GST_HST")
	v.Set(ui.FieldSupplierTaxValue, "123456789 RT0001")
	v.Del(ui.FieldSupplierBankInst)
	v.Del(ui.FieldSupplierBankTransit)
	for _, date := range []string{ui.FieldSupplierAddressFrom, ui.FieldSupplierBankFrom} {
		v.Set(date, "2099-01-01")
	}
	created := supplierIn(t, b.do(http.MethodPost, "/suppliers/new", v))
	inventoried(t, "POST /suppliers/new", rec.take())
	n := b.get(supplierPath(created) + "?done=created").page(t)
	holds(t, "the new supplier", n.mainText(), "Waiting for approval", "The supplier was requested.", "Name Tyrell", "Legal name Tyrell Corp. FZE", "NT30",
		"Legal address 1 Main St Floor 2 Dubai 00000 Dubai DE 2099-01-01", "CA_GST_HST •••• ", "New partner Waiting for approval Onboarding",
		"Open the approval request")
	for _, secret := range []string{"123456789 RT0001", "DE89370400440532013000"} {
		if strings.Contains(n.raw, secret) {
			t.Errorf("the new supplier's page: holds %q", secret)
		}
	}
	if len(n.all("form", "")) != 1 { // the sign-out's
		t.Error("a pending supplier: a decision is offered")
	}

	rec.take()
	r := decideSupplierAs(b, f.Vendor, ui.SupplierBlock, "Fraud alert")
	if r.status != http.StatusSeeOther || r.location() != supplierPath(f.Vendor)+"?done=block" {
		t.Fatalf("a block: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /suppliers/{id}/block", rec.take())
	holds(t, "the blocked supplier", b.get(r.location()).page(t).mainText(), "Supplier BP90000002 Blocked", "The supplier is blocked.",
		"Block Applied Fraud alert", "Ask to unblock the supplier")
	r = decideSupplierAs(b, f.Vendor, ui.SupplierUnblock, "Cleared by the bank")
	if r.status != http.StatusSeeOther || r.location() != supplierPath(f.Vendor)+"?done=unblock" {
		t.Fatalf("an unblocking: got %d to %q: %s", r.status, r.location(), r.body)
	}
	holds(t, "the unblocking requested", b.get(r.location()).page(t).mainText(), "Supplier BP90000002 Blocked", "The unblocking was requested.",
		"Unblock Waiting for approval Cleared by the bank")
	rec.take()
	r = decideSupplierAs(b, f.Vendor, ui.SupplierUnblock, "Again")
	status(t, "a second unblocking", r, http.StatusConflict)
	inventoried(t, "POST /suppliers/{id}/unblock", rec.take())
	again := r.page(t)
	holds(t, "a second unblocking", again.mainText(), "The decision was refused", "already waiting for approval")
	if kept := supplierForm(again, f.Vendor, ui.SupplierUnblock); kept == nil || !strings.Contains(text(kept), "Again") {
		t.Error("a second unblocking: the reason typed is not kept in its form")
	}
}
