package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestDefaultCompanyInTheBrowser: a report whose address names no company
// opens on the company of the page the person came from (batch 131, lane
// defaults), not on the first by name. The approver reads Acme GmbH's
// (2000) cost center balances of 2026, which hold the 300.00 posted on
// cost center 1000; then the same report without a company, reached from
// that page as a link would reach it, is Acme GmbH's again, with its
// figures. Opened with no page before, it is the first company's by name,
// Acme Corp US (1000), as before.
func TestDefaultCompanyInTheBrowser(t *testing.T) {
	s := newCoReports(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	ctx, errs := tab(t, browserCtx, "", 1280)
	// chosen waits until the tab is at path, exactly, with company want
	// chosen: the report keeps the address it was opened at. The
	// choice is the condition waited for: every company's name is in the
	// choice's options whichever is chosen, so a wait for a name would end
	// as soon as the page was drawn.
	chosen := func(path, want, why string) {
		t.Helper()
		var last string
		pgtest.Eventually(t, 20*time.Second, func() bool {
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			got, err := chromedp.Run(c, chromedp.Evaluate[string](
				`location.pathname + location.search + " " + (document.querySelector('#co-company')?.value ?? "none")`))
			last = got
			at, company, _ := strings.Cut(got, " ")
			return err == nil && at == path && company == want
		}, "%s: the tab did not reach %s with company %s chosen: %s", why, path, want, lastSeen{&last})
	}
	unnamed := "/center-balances?fiscal_year=2026"
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+unnamed)); err != nil {
		t.Fatal(err)
	}
	chosen(unnamed, s.f.US.String(), "the company with no page before (the first by name)")
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/center-balances"+s.query())); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "/center-balances?", "300.00")
	// A navigation the page starts sends its address as the Referer, as a
	// link the person follows does.
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`location.assign("`+unnamed+`")`)); err != nil {
		t.Fatal(err)
	}
	chosen(unnamed, s.f.DE.String(), "the company after Acme GmbH's page")
	waitForText(t, ctx, unnamed, "300.00")
	for _, e := range errs.errors() {
		t.Errorf("browser: %s", e)
	}
}
