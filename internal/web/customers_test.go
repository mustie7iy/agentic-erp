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

// customerPermissions are what the customers' screens need besides the
// stack's own (which read and request partners and read companies).
var customerPermissions = []string{"ledger.account.read", "credit.limit.read", "credit.limit.write", "sales.customer_sales_data.read", "sales.order.read",
	"receivables.invoice.read"}

// receivablesAccount adds company 2000's customer reconciliation account 120000
// to its chart (the fixture has none) and returns its id.
func receivablesAccount(t *testing.T, f fixture.Env) uuid.UUID {
	t.Helper()
	account := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO ledger.gl_account (tenant_id, id, chart_id, number, name, account_type, reconciliation_kind, status, created_by, updated_by)
		SELECT $1, $2, chart_id, '120000', 'Trade receivables', 'asset', 'customer', 'active', $4, $4 FROM ledger.gl_account WHERE id = $3`,
		f.Tenant.ID, account, f.Account(t, "2000", "211000"), f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO ledger.company_account (tenant_id, legal_entity_id, account_id, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`,
		f.Tenant.ID, f.DE, account, f.Tenant.Human.ID)
	return account
}

// customerIn sets the customer up in company 2000 on the receivables
// account with payment terms NT30.
func customerIn(t *testing.T, f fixture.Env, customer, account uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, account, f.Tenant.Human.ID)
}

// customersStack is the workspace in front of a configured tenant whose
// approver may read and request partners and read and set credit limits:
// the customer Northwind set up in company 2000.
func customersStack(t *testing.T) (*stack, fixture.Env, uuid.UUID) {
	t.Helper()
	var env fixture.Env
	var customer uuid.UUID
	s := newStack(t, stackOptions{permissions: customerPermissions, seed: func(f fixture.Env) {
		env = f
		customer = f.Customer(t, "C0001", "Northwind")
		customerIn(t, f, customer, receivablesAccount(t, f))
	}})
	return s, env, customer
}

// TestCustomers: against the real API, the list finds the customer; its
// page shows its company data and its exposure with no limit; the form
// requests a new customer with its company data, which is then pending;
// a first credit limit is asked for and waits for approval, its change
// linked to its request and no further change offered while it waits.
// Each route calls only the operations its inventory lists.
func TestCustomers(t *testing.T) {
	t.Parallel()
	s, f, customer := customersStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	l := b.get("/customers?name_prefix=North")
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "C0001 Northwind DE Organization Active", "New customer")
	inventoried(t, "GET /customers", rec.take())

	p := b.get(customerPath(customer))
	status(t, "the customer", p, http.StatusOK)
	holds(t, "the customer", p.page(t).mainText(), "Customer C0001 Active", "Acme GmbH 120000 NT30 No Shown", "Open items (0)", "No limit in effect",
		"No credit limit is set for this customer.")
	inventoried(t, "GET /customers/{id}", rec.take())

	form := b.get("/customers/new").page(t).form("/customers/new")
	inventoried(t, "GET /customers/new", rec.take())
	v := customerValues(field(form, "csrf_token"), f.DE)
	v.Set(ui.FieldSupplierCountry, "DE")
	v.Set(ui.FieldSupplierTaxCountry, "CA")
	v.Set(ui.FieldSupplierTaxScheme, "CA_GST_HST")
	v.Set(ui.FieldSupplierTaxValue, "123456789 RT0001")
	v.Set(ui.FieldSupplierAddressFrom, "2099-01-01")
	r := b.do(http.MethodPost, "/customers/new", v)
	if r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), ui.CustomersPath+"/") {
		t.Fatalf("a new customer: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /customers/new", rec.take())
	holds(t, "the new customer", b.get(r.location()).page(t).mainText(), "Waiting for approval", "The customer was requested.", "120000 NT30")
	inventoried(t, "GET /customers/{id}", rec.take())

	in := ui.CustomerCreditLimitIn(customer.String(), f.DE.String())
	lf := b.get(in)
	status(t, "the limit's page", lf, http.StatusOK)
	holds(t, "the limit's page", lf.page(t).mainText(), "No credit limit is set in this company yet.", "Set the limit")
	inventoried(t, "GET /customers/{id}/credit-limit", rec.take())
	send := func(amount string) response {
		lf := b.get(in).page(t).form(ui.CustomerCreditLimitPath(customer.String()))
		return b.do(http.MethodPost, ui.CustomerCreditLimitPath(customer.String()), url.Values{"csrf_token": {field(lf, "csrf_token")},
			"idempotency_key": {field(lf, "idempotency_key")}, "if_match": {field(lf, "if_match")}, ui.FieldCompany: {f.DE.String()},
			ui.FieldLimitAmount: {amount}})
	}
	rec.take() // the form's own read, inventoried above
	r = send("5000")
	if r.status != http.StatusSeeOther || r.location() != in+"&done=requested" {
		t.Fatalf("a first limit: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /customers/{id}/credit-limit", rec.take())
	w := b.get(r.location()).page(t)
	holds(t, "the limit asked for", w.mainText(), "The limit was asked for.", "Not yet approved", "A change waits for approval", "First limit Waiting for approval",
		"Open the approval request")
	if offeredForm(w, ui.CustomerCreditLimitPath(customer.String())) != nil {
		t.Error("a limit waiting: a form is offered")
	}
	holds(t, "the customer's limits", b.get(customerPath(customer)).page(t).mainText(), "Not yet approved A change waits for approval")
}
