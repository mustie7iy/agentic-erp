package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// leases is the stack of a tenant whose accountant keeps lease contracts
// in company 2000 (batch 122): LC1 entered and activated, LC2 a draft,
// both with the fixture's supplier as lessor under cost center CC-LEASE,
// and January 2026 run for the company.
type leases struct {
	stack
	company, active, draft, run string
}

func newLeases(t *testing.T) leases {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) { fixture.LeaseAccounts(doc, true) }, "tenancy.org.read", "ledger.entry.read",
		"ledger.cost_center.read", "leases.contract.read", "leases.contract.write", "leases.contract.activate", "leases.run.post", "leases.contract.modify")
	center := f.CostCenterFrom(t, f.DE, "CC-LEASE", "2026-01-01", nil)
	body := fmt.Sprintf(`{"legal_entity_id":%q,"lessor_id":%q,"commencement_date":"2026-01-01","term_months":36,"payment_amount":{"amount":"1000.00",
		"currency":"EUR"},"payment_frequency":"monthly","payment_timing":"advance","annual_discount_rate_percent":"6","cost_center_id":%q}`, f.DE, f.Supplier, center)
	active, _ := f.Must(201, "POST", "/v1/lease-contracts", body, "")
	draft, _ := f.Must(201, "POST", "/v1/lease-contracts", body, "")
	f.Must(200, "POST", fmt.Sprintf("/v1/lease-contracts/%s:activate", active["id"]), "", `"1"`)
	run, _ := f.Must(201, "POST", "/v1/lease-runs", fmt.Sprintf(`{"legal_entity_id":%q,"fiscal_year":2026,"fiscal_period":1}`, f.DE), "")
	return leases{stack: stackFor(t, f.Tenant, f.Tenant.Human), company: f.DE.String(), active: fmt.Sprintf("/leases/%s", active["id"]),
		draft: fmt.Sprintf("/leases/%s", draft["id"]), run: fmt.Sprintf("/lease-runs/%s", run["id"])}
}

// checkLeasePages checks the contracts' list, the new contract's form,
// both contracts' pages and their schedules, the draft's correction, the
// runs' list, the run's form and page and the split, in the languages at
// a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkLeasePages(t *testing.T, s leases, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/leases?status=all", "/leases/new", s.active, s.active + "?tab=schedule", s.draft, s.draft + "?tab=schedule", s.draft + "/edit",
		"/lease-runs", "/lease-runs/new", s.run, s.active + "/modify", s.active + "/modifications", "/lease-liability-split?legal_entity_id=" + s.company + "&key_date=2026-01-31"}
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

// TestLeasesInTheBrowser: the lease pages in English and French.
func TestLeasesInTheBrowser(t *testing.T) {
	checkLeasePages(t, newLeases(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestLeasesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestLeasesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkLeasePages(t, newLeases(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestLeaseJobsInTheBrowser: the accountant's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they open the
// drafts, go to LC2 and activate it, landing on its page that says so
// with no activation offered any more; at a desktop's they run February
// 2026 for the company, landing on the run's page that says it posted.
func TestLeaseJobsInTheBrowser(t *testing.T) {
	s := newLeases(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	link := fmt.Sprintf(`a[href=%q]`, s.draft)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/leases?status=draft"), chromedp.WaitVisible(chromedp.CSS(link)), chromedp.Click(chromedp.CSS(link)),
		chromedp.WaitVisible(chromedp.CSS("details:has(#lease-activate-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#lease-activate-button) > summary")), chromedp.Click(chromedp.CSS("#lease-activate-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=activated", "Le contrat est actif")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "lease-activated-390")
	if forms, err := chromedp.Run(phone, chromedp.Evaluate[int](`document.querySelectorAll('#lease-activate').length`)); err != nil || forms != 0 {
		t.Errorf("an active contract: got %d activations offered (%v), want none", forms, err)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/lease-runs/new?legal_entity_id="+s.company),
		chromedp.WaitVisible(chromedp.CSS("#lease-run-button")), chromedp.SetValue(chromedp.CSS("#lease-run-year"), "2026"),
		chromedp.SetValue(chromedp.CSS("#lease-run-period"), "2"), chromedp.Click(chromedp.CSS("#lease-run-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The lease run is posted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "lease-run-posted-1280")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
