package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// allocations is the stack of a tenant whose approver allocates costs:
// company 2000's cost centers (fixture.CostCenters), 900.00 EUR of office
// costs on center 1000 in November 2026, key figure EMPL with values in
// November, and cycle SHARED distributing center 1000's costs to 2000,
// run for November.
type allocations struct {
	stack
	company, cycle, run, key string
}

func newAllocations(t *testing.T) allocations {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "ledger.entry.read", "ledger.entry.post", "ledger.account.read", "audit.event.read",
		"controlling.allocation.read", "controlling.allocation.write", "controlling.allocation.run", "controlling.key_figure.read",
		"controlling.key_figure.write")
	c := f.CostCenters(t, nil)
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-11-10", "posting_date": "2026-11-10",
		"currency": "EUR", "header_text": "Office costs", "lines": [
		{"account_id": %q, "amount": {"amount": "900.00", "currency": "EUR"}, "cost_center_id": %q},
		{"account_id": %q, "amount": {"amount": "-900.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "520000"), c.Admin,
		f.Account(t, "2000", "100000")), "")
	key, _ := f.Must(201, "POST", "/v1/statistical-key-figures", fmt.Sprintf(`{"legal_entity_id": %q, "code": "EMPL", "name": "Employees",
		"unit": "EA"}`, f.DE), "")
	f.Must(201, "POST", "/v1/statistical-key-figures/"+key["id"].(string)+"/postings", fmt.Sprintf(`{"fiscal_year": 2026, "fiscal_period": 11,
		"lines": [{"cost_center_id": %q, "value": "3"}, {"cost_center_id": %q, "value": "1.5"}]}`, c.Sales, c.Admin), "")
	cycle, tag := f.Must(201, "POST", "/v1/allocation-cycles", fmt.Sprintf(`{"legal_entity_id": %q, "code": "SHARED", "name": "Shared services",
		"kind": "distribution", "share_basis": "fixed_percentages", "sender_cost_center_id": %q,
		"receivers": [{"cost_center_id": %q, "percentage": "100"}]}`, f.DE, c.Admin, c.Sales), "")
	run, _ := f.Must(200, "POST", "/v1/allocation-cycles/"+cycle["id"].(string)+":run", `{"fiscal_year": 2026, "fiscal_period": 11}`, tag)
	return allocations{stack: stackFor(t, f.Tenant, f.Approver), company: f.DE.String(), cycle: cycle["id"].(string),
		run: run["run"].(map[string]any)["id"].(string), key: key["id"].(string)}
}

// checkAllocationPages checks the lane's lists, a cycle's, a run's and a
// key figure's pages and their forms, in the languages at a desktop's and
// a phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkAllocationPages(t *testing.T, a allocations, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, a.stack)
	paths := []string{"/allocation-cycles", "/allocation-cycles/" + a.cycle, "/allocation-cycles/new?legal_entity_id=" + a.company,
		"/allocation-cycles/" + a.cycle + "/run", "/allocation-runs", "/allocation-runs/" + a.run, "/key-figures", "/key-figures/new",
		"/key-figures/" + a.key + "?fiscal_year=2026&period=11", "/key-figures/" + a.key + "/post"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, a.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestAllocationsInTheBrowser: the allocation pages in English and French.
func TestAllocationsInTheBrowser(t *testing.T) {
	checkAllocationPages(t, newAllocations(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAllocationsInPseudoLocalesInTheBrowser: the allocation pages in both
// pseudo-locales.
func TestAllocationsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAllocationPages(t, newAllocations(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestAllocJobsInTheBrowser: the controller's jobs as they do them, each
// state checked by axe. At a desktop's width they run SHARED for November
// again and are told it was already run; they open the run, reverse it
// after confirming, and run the cycle for November once more. At a
// phone's width, in French, they post a value of EMPL typed in their
// locale and see the period's values.
func TestAllocJobsInTheBrowser(t *testing.T) {
	a := newAllocations(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, a.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	runForm := func() []chromedp.Action[chromedp.Void] {
		return []chromedp.Action[chromedp.Void]{
			chromedp.Navigate(a.url + "/allocation-cycles/" + a.cycle + "/run"),
			chromedp.WaitVisible(chromedp.CSS("#alloc-run-open")),
			chromedp.Click(chromedp.CSS("#alloc-run-open")),
			chromedp.WaitVisible(chromedp.CSS("#alloc-run-period")),
			chromedp.SetValue(chromedp.CSS("#alloc-run-year"), "2026"), // the form offers the company's year today, 2027's from January
			chromedp.SendKeys(chromedp.CSS("#alloc-run-period"), "11"),
			chromedp.Evaluate[chromedp.Void](`document.querySelector('#alloc-run-button').scrollIntoView({block: "center"})`),
			chromedp.Click(chromedp.CSS("#alloc-run-button")),
		}
	}
	if err := chromedp.Do(desk, runForm()...); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/run", "already run for this period")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(a.url+"/allocation-runs/"+a.run),
		chromedp.WaitVisible(chromedp.CSS("#alloc-reverse-open")),
		chromedp.Click(chromedp.CSS("#alloc-reverse-open")),
		chromedp.WaitVisible(chromedp.CSS("#alloc-reverse-button")),
		chromedp.Click(chromedp.CSS("#alloc-reverse-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=reversed", "The run was reversed.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, runForm()...); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The cycle was run and its entry posted.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(a.url+"/key-figures/"+a.key+"/post"),
		chromedp.WaitVisible(chromedp.CSS("#alloc-post-form")),
		chromedp.SetValue(chromedp.CSS("#alloc-post-year"), "2026"),
		chromedp.SendKeys(chromedp.CSS("#alloc-post-period"), "11"),
		chromedp.SendKeys(chromedp.CSS("#line-1-cost_center"), "2000"),
		chromedp.SendKeys(chromedp.CSS("#line-1-value"), "2,5"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#alloc-post-send').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#alloc-post-send")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=posted", "Les valeurs ont été comptabilisées.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The run refused by the API is answered 409, the browser's to log.
		if strings.Contains(e, "status of 409") && strings.HasSuffix(e, "/run") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
