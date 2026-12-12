package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// receivablesData is what receivablesStack's tenant holds.
type receivablesData struct {
	f        fixture.Env
	customer uuid.UUID
	outsider pgtest.Actor // may read companies alone
}

// customerItems gives company 2000 the customer reconciliation account
// 120000 and the number range of the entries customer invoices post
// (journal_dr), as receivables' own tests do.
func customerItems(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
	for _, y := range fixture.Years() {
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999})
	}
}

// postCustomerInvoice enters and posts an invoice of company 2000 in EUR
// to the customer, of one item of the net amount on revenue account
// 400000 without tax, dated and posted on the day.
func postCustomerInvoice(t *testing.T, f fixture.Env, customer uuid.UUID, amount, day string) {
	t.Helper()
	body := fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q, "currency": "EUR", "items": [{"account_id": %q,
		"net_amount": {"amount": %q, "currency": "EUR"}}]}`, f.DE, customer, day, f.Account(t, "2000", "400000"), amount)
	got, _ := f.Must(201, "POST", "/v1/customer-invoices", body, "")
	f.Must(200, "POST", fmt.Sprintf("/v1/customer-invoices/%v:post", got["id"]), fmt.Sprintf(`{"posting_date": %q}`, day), `"1"`)
}

// receivablesStack is the workspace in front of a configured tenant whose
// approver reads receivables, entries and customers: customer BP70000001
// Northwind Traders, set up in company 2000 on 120000 with NT30, owes an
// invoice of EUR 100.00 posted on 12 March (overdue since April) and one
// of EUR 50.00 posted on 1 December (due on 31 December); another person
// may read companies and nothing of receivables.
func receivablesStack(t *testing.T) (*stack, *receivablesData) {
	t.Helper()
	d := &receivablesData{}
	s := newStack(t, stackOptions{extend: customerItems, permissions: []string{permReadReceivables, "receivables.invoice.write",
		"receivables.invoice.post", permReadEntries}, seed: func(f fixture.Env) {
		d.f = f
		d.customer = f.Customer(t, "BP70000001", "Northwind Traders")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, d.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
		postCustomerInvoice(t, f, d.customer, "100.00", "2026-03-12")
		postCustomerInvoice(t, f, d.customer, "50.00", "2026-12-01")
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies)
	}})
	return s, d
}

// TestReceivablesPages: against the real API, the aging on 10 December
// shows the customer's two invoices, one not due and one more than 90
// days overdue, and leads to its statement, which lists both invoices,
// open, each linked to its entry; the download is the API's CSV with the
// totals; each page calls only the operations its inventory lists; a
// person without the receivables permission is refused by the API.
func TestReceivablesPages(t *testing.T) {
	t.Parallel()
	s, d := receivablesStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	company := "legal_entity_id=" + d.f.DE.String()

	r := b.get("/receivables/aging?" + company + "&key_date=2026-12-10")
	status(t, "the aging", r, http.StatusOK)
	aging := r.page(t)
	holds(t, "the aging", aging.mainText(), "Receivables aging", "BP70000001 Northwind Traders 2 50.00 EUR 0.00 EUR 0.00 EUR 0.00 EUR 100.00 EUR 0.00 EUR 150.00 EUR",
		"Total 1 customers 2 50.00 EUR")
	inventoried(t, "GET /receivables/aging", rec.take())

	statement := ""
	for _, a := range aging.all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, "/receivables/statement?") {
			statement = href
		}
	}
	if !strings.Contains(statement, "customer="+d.customer.String()) {
		t.Fatalf("the aging: got the statement link %q, want the customer's", statement)
	}
	st := b.get(statement)
	status(t, "the statement", st, http.StatusOK)
	holds(t, "the statement", st.page(t).mainText(), "Customer account statement", "Period 2026-01-01 to 2026-12-10",
		"Open at the period's end 150.00 EUR 150.00 EUR", "2026-03-12", "100.00 EUR 100.00 EUR Open due 2026-04-11", "Open due 2026-12-31")
	inventoried(t, "GET /receivables/statement", rec.take())

	csv := b.get("/receivables/aging.csv?" + company + "&key_date=2026-12-10")
	status(t, "the download", csv, http.StatusOK)
	holds(t, "the download", csv.body, `"row","id","code","name","currency"`, `"customer","`+d.customer.String()+`","BP70000001","Northwind Traders","EUR",1,2,150.00`,
		`"total",,,,"EUR",1,2,150.00`)
	inventoried(t, "GET /receivables/aging.csv", rec.take())

	outsider := s.as(d.outsider)
	for _, path := range []string{"/receivables/aging?" + company, "/receivables/statement?" + company + "&customer=" + d.customer.String()} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), "You do not have the permission this needs.")
	}
}
