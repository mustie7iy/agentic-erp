package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// billing is the stack of a configured tenant whose approver bills sales
// orders (batch 119): a customer set up in company 2000, two confirmed
// orders of free-text items delivered in full and one with nothing
// delivered, and a billing document of the first made through the API.
type billing struct {
	stack
	f                          fixture.Env
	billed, delivered, waiting uuid.UUID
	doc                        uuid.UUID
}

func newBilling(t *testing.T) billing {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
		// The entries customer invoices post draw their numbers from journal_dr, credit memos' from journal_dg.
		for _, y := range fixture.Years() {
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999},
				config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999})
		}
	}, "tenancy.org.read", "partner.supplier.read", "sales.billing.read", "sales.billing.write", "sales.billing.post", "sales.order.read",
		"receivables.invoice.read", "ledger.entry.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	s := billing{f: f}
	s.billed = f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 2503, Quantity: "2.5"})
	s.delivered = f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 1999, Quantity: "3"})
	s.waiting = f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 1000, Delivered: "0"})
	made, _ := f.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q, "billing_date": "2026-03-20"}`, s.billed), "")
	s.doc = uuid.MustParse(made["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func billingPage(id uuid.UUID) string { return "/billing/" + id.String() }

func billOrder(id uuid.UUID) string { return "/billing/new?order=" + id.String() }

// checkBillingPages checks the billing documents' list, a created
// document and the form for a delivered order, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkBillingPages(t *testing.T, s billing, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/billing", billingPage(s.doc), billOrder(s.delivered)} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestBillingInTheBrowser: the billing pages in English and French.
func TestBillingInTheBrowser(t *testing.T) {
	checkBillingPages(t, newBilling(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestBillingInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestBillingInPseudoLocalesInTheBrowser(t *testing.T) {
	checkBillingPages(t, newBilling(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestBillingJobsInTheBrowser: the biller's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they bill the order
// with nothing delivered and are told why, the goods issue of a stocked
// item named. At a desktop's they bill the delivered order, land on its
// new document, post it on a date and then cancel it with a reason; the
// page says each and offers nothing more once it is cancelled.
func TestBillingJobsInTheBrowser(t *testing.T) {
	s := newBilling(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+billOrder(s.waiting)), chromedp.WaitVisible(chromedp.CSS("#billing-date")),
		chromedp.SetValue(chromedp.CSS("#billing-date"), "2026-03-20"), chromedp.Click(chromedp.CSS("#billing-submit"))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/billing/new", "sortie de marchandises")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "billing-refused-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+billOrder(s.delivered)), chromedp.WaitVisible(chromedp.CSS("#billing-date")),
		chromedp.SetValue(chromedp.CSS("#billing-date"), "2026-03-20"), chromedp.Click(chromedp.CSS("#billing-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The billing document was created.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("details:has(#billing-post-button) > summary")), chromedp.SetValue(chromedp.CSS("#billing-post-date"), "2026-03-20"), chromedp.Click(chromedp.CSS("#billing-post-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The billing document was posted as a customer invoice.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "billing-posted-1280")
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("details:has(#billing-cancel-button) > summary")),
		chromedp.SetValue(chromedp.CSS("#billing-cancel-text"), "Billed at the wrong price."),
		chromedp.SetValue(chromedp.CSS("#billing-cancel-date"), "2026-03-21"), chromedp.Click(chromedp.CSS("#billing-cancel-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=cancelled", "The billing document was cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#billing-post-button, #billing-cancel-button').length`)); err != nil || forms != 0 {
		t.Errorf("a cancelled document: got %d actions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused billing is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
