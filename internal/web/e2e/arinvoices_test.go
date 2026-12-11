package e2e

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// arInvoices is the stack of a configured tenant whose approver bills
// customers in company 2000 (batch 119), its documents made through the
// API: a draft invoice, a posted invoice and a posted credit memo of it,
// each of EUR 1,000.00 untaxed to one customer.
type arInvoices struct {
	stack
	f                   fixture.Env
	draft, posted, memo string // the documents' ids
}

// arCustomerAccounts gives company 2000 its customer reconciliation
// account and the number ranges of the entries invoices and credit memos
// post.
func arCustomerAccounts(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
	for _, y := range fixture.Years() {
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999})
	}
}

func newArInvoices(t *testing.T) arInvoices {
	t.Helper()
	f := fixture.NewWith(t, nil, arCustomerAccounts, "tenancy.org.read", "partner.supplier.read", "ledger.entry.read", "ledger.account.read",
		"receivables.invoice.read", "receivables.invoice.write", "receivables.invoice.post")
	customer := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		VALUES ($1, $2, 'BP70000001', 'organization', 'Northwind Traders', 'DE', 'active', $3, $3)`, f.Tenant.ID, customer, f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, f.Tenant.ID, customer, f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	enter := func(kind, reference string, post bool) string {
		ref := ""
		if reference != "" {
			ref = fmt.Sprintf(`, "reference_invoice_id": %q`, reference)
		}
		doc, _ := f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "kind": %q, "invoice_date": "2026-03-20",
			"currency": "EUR"%s, "items": [{"description": "Consulting", "account_id": %q, "net_amount": {"amount": "1000.00", "currency": "EUR"}}]}`,
			f.DE, customer, kind, ref, f.Account(t, "2000", "400000")), "")
		id := doc["id"].(string)
		if post {
			f.Must(200, "POST", "/v1/customer-invoices/"+id+":post", `{}`, `"1"`)
		}
		return id
	}
	s := arInvoices{f: f}
	s.draft, s.posted = enter("invoice", "", false), enter("invoice", "", true)
	s.memo = enter("credit_memo", s.posted, true)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkArInvoicePages checks the list, the three documents and the form,
// in the languages at a desktop's and a phone's width, with every check
// of TestPagesInTheBrowser and axe at zero.
func checkArInvoicePages(t *testing.T, s arInvoices, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/customer-invoices", "/customer-invoices/" + s.draft, "/customer-invoices/" + s.posted, "/customer-invoices/" + s.memo,
		"/customer-invoices/new?legal_entity_id=" + s.f.DE.String()}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestArInvoicesInTheBrowser: the customer invoice pages in English and
// French.
func TestArInvoicesInTheBrowser(t *testing.T) {
	checkArInvoicePages(t, newArInvoices(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestArInvoicesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestArInvoicesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkArInvoicePages(t, newArInvoices(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}
