package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// billingData is what billingStack's tenant holds.
type billingData struct {
	f                  fixture.Env
	delivered, waiting uuid.UUID // confirmed orders: one delivered in full, one with nothing delivered
}

// withReceivables gives company 2000 the customers' reconciliation
// account 120000, which a posted billing document's invoice debits, and
// the number ranges of the entries its invoice and credit memo post.
func withReceivables(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true})
	// The entries customer invoices post draw their numbers from journal_dr, credit memos' from journal_dg.
	for _, y := range fixture.Years() {
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999})
	}
}

// billingStack is the workspace in front of a configured tenant whose
// approver bills, posts and cancels: a customer set up in company 2000 on
// receivables account 120000 with payment term NT30, and two confirmed
// orders of free-text items to it, one delivered in full (EUR 25.03) and
// one with nothing delivered.
func billingStack(t *testing.T) (*stack, *billingData) {
	t.Helper()
	d := &billingData{}
	s := newStack(t, stackOptions{extend: withReceivables, permissions: append([]string{permReadReceivables, permReadEntries, "ledger.account.read"}, billingPerms[:4]...),
		seed: func(f fixture.Env) {
			d.f = f
			customer := f.Customer(t, "BP70000001", "Northwind Traders")
			pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
				created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
			d.delivered = f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 2503, Quantity: "2.5"})
			d.waiting = f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 1000, Delivered: "0"})
		}})
	return s, d
}

// TestBilling: against the real API, the list is empty until the person
// bills; the form shows the order with what is delivered of it; the order
// with nothing delivered is refused by the API, said in the form's words
// with the date kept; the delivered one is billed, its document posted as
// a customer invoice with its journal entry linked, then cancelled with a
// credit memo; the list shows it. Each route calls only what its inventory
// lists.
func TestBilling(t *testing.T) {
	t.Parallel()
	s, d := billingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get("/billing")
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No billing documents here yet.")
	inventoried(t, "GET /billing", rec.take())

	form := b.get("/billing/new?order=" + d.waiting.String())
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /billing/new", rec.take())
	holds(t, "the form", form.page(t).mainText(), "Northwind Traders", "10.00 EUR")
	send := func(order uuid.UUID) response {
		f := formTo(b.get("/billing/new?order="+order.String()).page(t), "/billing/new")
		rec.take()
		return b.do(http.MethodPost, "/billing/new", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
			"order": {field(f, "order")}, "date": {"2026-03-20"}})
	}
	nothing := send(d.waiting)
	status(t, "nothing to bill", nothing, http.StatusUnprocessableEntity)
	inventoried(t, "POST /billing/new", rec.take())
	holds(t, "nothing to bill", nothing.page(t).mainText(), "Nothing of this order is delivered and not yet billed.", "goods issue")

	billed := send(d.delivered)
	status(t, "billed", billed, http.StatusSeeOther)
	rec.take()
	doc := billed.location()
	created := b.get(doc)
	status(t, "the document", created, http.StatusOK)
	inventoried(t, "GET /billing/{id}", rec.take())
	holds(t, "the document", created.page(t).mainText(), "The billing document was created.", "Not posted", "BRACKET-M8", "25.03")

	act := func(verb string, v url.Values) response {
		f := formTo(b.get(strings.TrimSuffix(doc, "?done=created")).page(t), strings.TrimSuffix(doc, "?done=created")+"/"+verb)
		rec.take()
		v.Set("csrf_token", field(f, "csrf_token"))
		v.Set("idempotency_key", field(f, "idempotency_key"))
		v.Set("if_match", field(f, "if_match"))
		r := b.do(http.MethodPost, strings.TrimSuffix(doc, "?done=created")+"/"+verb, v)
		inventoried(t, "POST /billing/{id}/"+verb, rec.take())
		return r
	}
	posted := act("post", url.Values{"date": {"2026-03-20"}})
	status(t, "posted", posted, http.StatusSeeOther)
	p := b.get(posted.location()).page(t)
	holds(t, "posted", p.mainText(), "The billing document was posted as a customer invoice.", "Posted", "The customer invoice", "The invoice's journal entry")
	if !strings.Contains(p.raw, `href="/customer-invoices/`) || !strings.Contains(p.raw, `href="/journal/entries/`) {
		t.Errorf("posted: got no link to the invoice and its entry in %s", p.mainText())
	}

	cancelled := act("cancel", url.Values{"comment": {"Billed at the wrong price."}, "date": {"2026-03-21"}})
	status(t, "cancelled", cancelled, http.StatusSeeOther)
	holds(t, "cancelled", b.get(cancelled.location()).page(t).mainText(), "The billing document was cancelled.", "Billed at the wrong price.", "The credit memo")
	rec.take()
	holds(t, "the list", b.get("/billing").page(t).mainText(), "Cancelled", "Northwind Traders")
	inventoried(t, "GET /billing", rec.take())
}
