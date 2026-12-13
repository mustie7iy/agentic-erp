package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// explore is the stack of a configured tenant whose approver explores
// the figures and maps the processes: company 2000 has 500.00 EUR of
// revenue in March 2026 and a parked supplier invoice of 5 March 2026.
type explore struct {
	stack
	company string
}

func newExplore(t *testing.T) explore {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "partner.supplier.read", "ledger.entry.post", "ledger.entry.read", "ledger.account.read",
		"analytics.query.run", "processmining.log.read")
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"), f.Account(t, "2000", "400000")), "")
	account := f.Account(t, "2000", "520000")
	f.SupplierDocument(t, f.DE, f.Supplier, "invoice", "parked", "EUR", "2026-03-05", fixture.InvoiceItem{Net: 100, Account: &account})
	return explore{stack: stackFor(t, f.Tenant, f.Approver), company: f.DE.String()}
}

// checkExplorePages checks the explorer with an answer, the documents
// behind its row, the forecast and the process map, in the languages at
// a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkExplorePages(t *testing.T, c explore, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	paths := []string{"/analytics?metric=revenue&dimension=company&dimension=fiscal_month",
		"/analytics/documents?metric=revenue&dimension=company&row.company=2000",
		"/analytics/forecast?metric=revenue&company=2000&periods_ahead=1&window=1",
		"/process-maps?legal_entity_id=" + c.company + "&from=2026-03-01&to=2026-03-31"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestExploreInTheBrowser: the explorer's pages in English and French.
func TestExploreInTheBrowser(t *testing.T) {
	checkExplorePages(t, newExplore(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestExploreInPseudoLocalesInTheBrowser: the explorer's pages in both
// pseudo-locales.
func TestExploreInPseudoLocalesInTheBrowser(t *testing.T) {
	checkExplorePages(t, newExplore(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestExploreJobsInTheBrowser: the analyst's jobs as they do them, each
// state checked by axe. At a desktop's width they choose revenue by
// company, see its figure and open the documents behind its row. At a
// phone's width, in French, they map purchase to pay for March 2026.
func TestExploreJobsInTheBrowser(t *testing.T) {
	c := newExplore(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/analytics"),
		chromedp.WaitVisible(chromedp.CSS("#explore-metric")),
		chromedp.SetValue(chromedp.CSS("#explore-metric"), "revenue"),
		chromedp.SetValue(chromedp.CSS("#explore-dimension-1"), "company"),
		chromedp.Submit(chromedp.CSS("#explore-metric")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "metric=revenue", "500.00")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS(`a[href^="/analytics/documents"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/analytics/documents", "Journal entry")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/process-maps"),
		chromedp.WaitVisible(chromedp.CSS("#process-from")),
		chromedp.SetValue(chromedp.CSS("#process-from"), "2026-03-01"),
		chromedp.SetValue(chromedp.CSS("#process-to"), "2026-03-31"),
		chromedp.Submit(chromedp.CSS("#process-from")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "from=2026-03-01", "Cas ouverts")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
