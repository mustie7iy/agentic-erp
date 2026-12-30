package e2e

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// collections is the stack of a configured tenant whose collector works
// company 2000's overdue customers: Southwind owes an invoice of EUR
// 100.00 due 31 March 2026 and one of EUR 40.00 due 1 May, which it
// disputes; a dunning run at 30 June proposes the first and leaves the
// disputed one out.
type collections struct {
	stack
	f       fixture.Env
	run     uuid.UUID // proposed at 30 June
	dispute uuid.UUID // open
	// collector is the person signed in (lane scrcoll: assigned
	// customers, and the dispute cases' assignee).
	collector pgtest.Actor
	customer  uuid.UUID // Southwind
}

// withCollections gives company 2000 the customer reconciliation account
// 120000, the number ranges of the entries customer invoices and credit
// memos post (a case resolved by credit memo posts one), and two dunning
// levels.
func withCollections(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true})
	de.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}, {Level: 2, DaysOverdue: 30}}
	for _, y := range fixture.Years() {
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000,
			Last: 999999}, config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999})
	}
}

// collectionPerms are what a collector's work asks for.
var collectionPerms = []string{"tenancy.org.read", "collections.worklist.read", "collections.dunning.read", "collections.dunning.run",
	"collections.dispute.read", "collections.dispute.resolve", "collections.dispute.write", "receivables.invoice.read", "receivables.invoice.write",
	"receivables.invoice.post", "ledger.entry.read"}

func newCollections(t *testing.T, more ...string) collections {
	t.Helper()
	f := fixture.NewWith(t, nil, withCollections, append(slices.Clone(collectionPerms), more...)...)
	s := collections{f: f}
	customer := f.Customer(t, "BP70000001", "Southwind")
	s.customer = customer
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
			created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	invoice := func(day, net string) string {
		inv, tag := f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q,
			"currency": "EUR", "items": [{"account_id": %q, "net_amount": {"amount": %q, "currency": "EUR"}}]}`,
			f.DE, customer, day, f.Account(t, "2000", "400000"), net), "")
		posted, _ := f.Must(200, "POST", "/v1/customer-invoices/"+inv["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
		return posted["journal_entry_id"].(string)
	}
	invoice("2026-03-01", "100.00")
	april := invoice("2026-04-01", "40.00")
	c, _ := f.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1,
		"disputed_amount": {"amount": "40.00", "currency": "EUR"}, "reason": "Delivered two weeks late"}`, f.DE, april), "")
	s.dispute = uuid.MustParse(c["id"].(string))
	run, _ := f.Must(201, "POST", "/v1/dunning-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, f.DE), "")
	s.run = uuid.MustParse(run["id"].(string))
	s.collector = f.Person(t, "collector")
	s.stack = stackWith(t, f.Tenant, s.collector, nil)
	return s
}

// checkCollectionPages checks the worklist, the runs, the run, the cases
// and the case, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkCollectionPages(t *testing.T, s collections, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/collections?key_date=2026-06-30&legal_entity_id=" + s.f.DE.String(), "/dunning", "/dunning/" + s.run.String(), "/disputes",
		"/disputes/" + s.dispute.String()}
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

// TestCollectionsInTheBrowser: the collections pages in English and
// French.
func TestCollectionsInTheBrowser(t *testing.T) {
	checkCollectionPages(t, newCollections(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCollectionsInPseudoLocalesInTheBrowser: the collections pages in
// both pseudo-locales.
func TestCollectionsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCollectionPages(t, newCollections(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCollectionsJobsInTheBrowser: the collector's jobs as they do them,
// each state checked by axe. At a desktop's width they confirm the
// proposed run and cancel it with a reason in its danger form. At a
// phone's, they close the dispute case as rejected with a reason.
func TestCollectionsJobsInTheBrowser(t *testing.T) {
	s := newCollections(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/dunning/"+s.run.String()),
		chromedp.WaitVisible(chromedp.CSS("#run-confirm-button")),
		chromedp.Click(chromedp.CSS("#run-confirm-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=confirmed", "The run is confirmed.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.WaitVisible(chromedp.CSS("details:has(#run-cancel-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#run-cancel-button) > summary")),
		chromedp.SendKeys(chromedp.CSS("#run-cancel-text"), "Run at the wrong key date"),
		chromedp.Click(chromedp.CSS("#run-cancel-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=cancelled", "The run is cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/disputes/"+s.dispute.String()),
		chromedp.WaitVisible(chromedp.CSS("details:has(#case-close-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#case-close-button) > summary")),
		chromedp.SetValue(chromedp.CSS("#case-outcome"), "rejected"),
		chromedp.SendKeys(chromedp.CSS("#case-close-text"), "Delivered on the agreed date"),
		chromedp.Click(chromedp.CSS("#case-close-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=closed", "The case is closed.")
	audit(t, phone, src, "en", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
